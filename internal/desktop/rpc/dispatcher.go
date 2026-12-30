package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"edzet/internal/model"
)

const (
	// RPCCallPath is the HTTP endpoint for calling registered Go service methods.
	RPCCallPath = "/edzet-rpc/call"
	// MaxRPCBodyBytes caps RPC request bodies at 64 MiB (large base64 imports/exports).
	MaxRPCBodyBytes = 64 << 20
	// DefaultSlowRPCThreshold is the duration above which an RPC call emits a warning log.
	DefaultSlowRPCThreshold = 100 * time.Millisecond
)

var (
	contextType = reflect.TypeFor[context.Context]()
	errorType   = reflect.TypeFor[error]()
)

type boundMethod struct {
	method       reflect.Method
	takesContext bool
	paramTypes   []reflect.Type
	isVariadic   bool
}

type registeredService struct {
	name     string
	receiver reflect.Value
	methods  map[string]*boundMethod
}

type callRequest struct {
	Service string            `json:"service"`
	Method  string            `json:"method"`
	Args    []json.RawMessage `json:"args"`
}

type rpcErrorResponse struct {
	Kind    string          `json:"kind"`
	Message string          `json:"message"`
	Cause   json.RawMessage `json:"cause,omitempty"`
}

// DispatcherStats reports diagnostic counters for RPC method invocations.
type DispatcherStats struct {
	TotalCalls uint64
	SlowCalls  uint64
	Panics     uint64
}

// Dispatcher exposes registered Go services over HTTP POST JSON-RPC without
// any Wails dependency.
type Dispatcher struct {
	mu              sync.RWMutex
	services        map[string]*registeredService
	marshalError    func(error) []byte
	slowThresholdNs atomic.Int64
	totalCalls      atomic.Uint64
	slowCalls       atomic.Uint64
	panics          atomic.Uint64
}

// NewDispatcher constructs a service dispatcher. If marshalError is non-nil,
// it serializes Go errors returned by service methods into the JSON cause field
// (matching Wails's MarshalError hook).
func NewDispatcher(marshalError func(error) []byte) *Dispatcher {
	d := &Dispatcher{
		services:     make(map[string]*registeredService),
		marshalError: marshalError,
	}
	d.slowThresholdNs.Store(int64(DefaultSlowRPCThreshold))
	return d
}

// SetSlowThreshold configures the duration above which an RPC call emits a
// slog.Warn log entry. A non-positive duration disables slow-call warnings.
func (d *Dispatcher) SetSlowThreshold(threshold time.Duration) {
	d.slowThresholdNs.Store(int64(threshold))
}

// Stats returns a snapshot of dispatcher invocation counters.
func (d *Dispatcher) Stats() DispatcherStats {
	return DispatcherStats{
		TotalCalls: d.totalCalls.Load(),
		SlowCalls:  d.slowCalls.Load(),
		Panics:     d.panics.Load(),
	}
}

// RegisterService registers all exported methods of svc under its Go struct
// type name (e.g. *desktop.WorkspaceService -> "WorkspaceService").
func (d *Dispatcher) RegisterService(svc any) error {
	if svc == nil {
		return errors.New("rpc: cannot register nil service")
	}
	t := reflect.TypeOf(svc)
	name := t.Name()
	if t.Kind() == reflect.Ptr {
		if reflect.ValueOf(svc).IsNil() {
			return errors.New("rpc: cannot register typed nil service")
		}
		name = t.Elem().Name()
	}
	if name == "" {
		return errors.New("rpc: service must have a named type")
	}
	return d.RegisterNamedService(name, svc)
}

// RegisterNamedService registers all exported methods of svc under an explicit name.
func (d *Dispatcher) RegisterNamedService(name string, svc any) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("rpc: service name cannot be empty")
	}
	if svc == nil {
		return errors.New("rpc: cannot register nil service")
	}
	rv := reflect.ValueOf(svc)
	if rv.Kind() == reflect.Ptr && rv.IsNil() {
		return errors.New("rpc: cannot register typed nil service")
	}
	rt := rv.Type()
	methods := make(map[string]*boundMethod, rt.NumMethod())
	for i := range rt.NumMethod() {
		m := rt.Method(i)
		if !m.IsExported() {
			continue
		}
		sig := m.Type
		paramStart := 1
		takesCtx := false
		if sig.NumIn() >= 2 && sig.In(1) == contextType {
			takesCtx = true
			paramStart = 2
		}
		paramTypes := make([]reflect.Type, 0, sig.NumIn()-paramStart)
		for p := paramStart; p < sig.NumIn(); p++ {
			paramTypes = append(paramTypes, sig.In(p))
		}
		methods[m.Name] = &boundMethod{
			method:       m,
			takesContext: takesCtx,
			paramTypes:   paramTypes,
			isVariadic:   sig.IsVariadic(),
		}
	}

	d.mu.Lock()
	d.services[name] = &registeredService{
		name:     name,
		receiver: rv,
		methods:  methods,
	}
	d.mu.Unlock()
	return nil
}

// ServeHTTP handles POST /edzet-rpc/call requests.
func (d *Dispatcher) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		rw.Header().Set("Allow", http.MethodPost)
		writeRPCError(rw, http.StatusMethodNotAllowed, "Error", "method not allowed", nil)
		return
	}

	r.Body = http.MaxBytesReader(rw, r.Body, MaxRPCBodyBytes)
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeRPCError(rw, http.StatusRequestEntityTooLarge, "Error", "RPC request body exceeds 64 MiB limit", nil)
			return
		}
		writeRPCError(rw, http.StatusBadRequest, "TypeError", "unable to read RPC request body", nil)
		return
	}

	var req callRequest
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		writeRPCError(rw, http.StatusBadRequest, "TypeError", "invalid RPC request JSON: "+err.Error(), nil)
		return
	}
	if strings.TrimSpace(req.Service) == "" || strings.TrimSpace(req.Method) == "" {
		writeRPCError(rw, http.StatusBadRequest, "TypeError", "RPC request must specify service and method", nil)
		return
	}

	d.mu.RLock()
	svc, ok := d.services[req.Service]
	var bm *boundMethod
	if ok {
		bm = svc.methods[req.Method]
	}
	d.mu.RUnlock()

	if !ok {
		writeRPCError(rw, http.StatusNotFound, "ReferenceError", fmt.Sprintf("unknown service %q", req.Service), nil)
		return
	}
	if bm == nil {
		writeRPCError(rw, http.StatusNotFound, "ReferenceError", fmt.Sprintf("unknown method %s.%s", req.Service, req.Method), nil)
		return
	}

	callArgs, argErr := buildCallArgs(r.Context(), svc.receiver, bm, req.Args, req.Service)
	if argErr != nil {
		writeRPCError(rw, http.StatusBadRequest, "TypeError", argErr.Error(), nil)
		return
	}

	d.totalCalls.Add(1)
	callStart := time.Now()
	result, hasResult, invokeErr := d.invokeMethod(req.Service, bm, callArgs)
	elapsed := time.Since(callStart)
	if threshold := time.Duration(d.slowThresholdNs.Load()); threshold > 0 && elapsed > threshold {
		d.slowCalls.Add(1)
		slog.Warn("slow RPC call", "service", req.Service, "method", req.Method, "duration", elapsed)
	}
	if invokeErr != nil {
		d.writeMethodError(rw, invokeErr)
		return
	}

	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
	if !hasResult {
		rw.WriteHeader(http.StatusOK)
		_, _ = rw.Write([]byte("null"))
		return
	}
	payload, err := json.Marshal(result)
	if err != nil {
		d.writeMethodError(rw, fmt.Errorf("marshal RPC response: %w", err))
		return
	}
	rw.WriteHeader(http.StatusOK)
	_, _ = rw.Write(payload)
}

func buildCallArgs(ctx context.Context, receiver reflect.Value, bm *boundMethod, rawArgs []json.RawMessage, serviceName string) ([]reflect.Value, error) {
	if bm.isVariadic {
		fixedCount := len(bm.paramTypes) - 1
		sliceType := bm.paramTypes[fixedCount]
		elemType := sliceType.Elem()

		callArgs := make([]reflect.Value, 0, 1+1+len(bm.paramTypes))
		callArgs = append(callArgs, receiver)
		if bm.takesContext {
			callArgs = append(callArgs, reflect.ValueOf(ctx))
		}
		for i := 0; i < fixedCount; i++ {
			val, err := unmarshalArg(rawArgs, i, bm.paramTypes[i], serviceName, bm.method.Name)
			if err != nil {
				return nil, err
			}
			callArgs = append(callArgs, val)
		}
		varSlice := reflect.MakeSlice(sliceType, 0, max(0, len(rawArgs)-fixedCount))
		for i := fixedCount; i < len(rawArgs); i++ {
			val, err := unmarshalArg(rawArgs, i, elemType, serviceName, bm.method.Name)
			if err != nil {
				return nil, err
			}
			varSlice = reflect.Append(varSlice, val)
		}
		callArgs = append(callArgs, varSlice)
		return callArgs, nil
	}

	if len(rawArgs) > len(bm.paramTypes) {
		return nil, fmt.Errorf("too many arguments for %s.%s: got %d, want at most %d", serviceName, bm.method.Name, len(rawArgs), len(bm.paramTypes))
	}

	callArgs := make([]reflect.Value, 0, 1+1+len(bm.paramTypes))
	callArgs = append(callArgs, receiver)
	if bm.takesContext {
		callArgs = append(callArgs, reflect.ValueOf(ctx))
	}
	for i, paramType := range bm.paramTypes {
		val, err := unmarshalArg(rawArgs, i, paramType, serviceName, bm.method.Name)
		if err != nil {
			return nil, err
		}
		callArgs = append(callArgs, val)
	}
	return callArgs, nil
}

func unmarshalArg(rawArgs []json.RawMessage, index int, targetType reflect.Type, serviceName, methodName string) (reflect.Value, error) {
	if index >= len(rawArgs) {
		return reflect.Zero(targetType), nil
	}
	trimmed := bytes.TrimSpace(rawArgs[index])
	if len(trimmed) == 0 {
		return reflect.Zero(targetType), nil
	}
	ptr := reflect.New(targetType)
	if err := json.Unmarshal(trimmed, ptr.Interface()); err != nil {
		return reflect.Value{}, fmt.Errorf("invalid argument %d for %s.%s: %w", index, serviceName, methodName, err)
	}
	return ptr.Elem(), nil
}

func (d *Dispatcher) invokeMethod(serviceName string, bm *boundMethod, callArgs []reflect.Value) (result any, hasResult bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			d.panics.Add(1)
			slog.Error("rpc method panicked",
				"service", serviceName,
				"method", bm.method.Name,
				"panic", r,
				"stack", string(debug.Stack()),
			)
			result = nil
			hasResult = false
			err = &model.Error{
				Code:    model.ErrUnavailable,
				Message: fmt.Sprintf("internal error invoking %s", bm.method.Name),
			}
		}
	}()

	var outs []reflect.Value
	if bm.isVariadic {
		outs = bm.method.Func.CallSlice(callArgs)
	} else {
		outs = bm.method.Func.Call(callArgs)
	}

	var (
		firstResult     any
		hasFirstResult  bool
		multiResults    []any
		returnedErrList []error
	)
	for _, out := range outs {
		if out.Type() == errorType {
			if !out.IsNil() {
				returnedErrList = append(returnedErrList, out.Interface().(error))
			}
			continue
		}
		val := out.Interface()
		if !hasFirstResult {
			firstResult = val
			hasFirstResult = true
		} else if multiResults == nil {
			multiResults = []any{firstResult, val}
		} else {
			multiResults = append(multiResults, val)
		}
	}

	if len(returnedErrList) > 0 {
		if len(returnedErrList) == 1 {
			return nil, false, returnedErrList[0]
		}
		return nil, false, errors.Join(returnedErrList...)
	}
	if multiResults != nil {
		return multiResults, true, nil
	}
	if hasFirstResult {
		return firstResult, true, nil
	}
	return nil, false, nil
}

func (d *Dispatcher) writeMethodError(rw http.ResponseWriter, err error) {
	var causeBytes []byte
	if d.marshalError != nil {
		causeBytes = d.marshalError(err)
	}
	if len(causeBytes) == 0 || !json.Valid(causeBytes) {
		causeBytes = defaultMarshalError(err)
	}

	message := extractErrorMessage(causeBytes, err.Error())
	writeRPCError(rw, http.StatusInternalServerError, "RuntimeError", message, json.RawMessage(causeBytes))
}

func defaultMarshalError(err error) []byte {
	var domain *model.Error
	if errors.As(err, &domain) {
		if data, mErr := json.Marshal(domain); mErr == nil {
			return data
		}
	}
	data, _ := json.Marshal(map[string]string{"message": err.Error()})
	return data
}

func extractErrorMessage(causeBytes []byte, fallback string) string {
	var envelope struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(causeBytes, &envelope); err == nil && strings.TrimSpace(envelope.Message) != "" {
		return envelope.Message
	}
	return fallback
}

func writeRPCError(rw http.ResponseWriter, status int, kind, message string, cause json.RawMessage) {
	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(rpcErrorResponse{
		Kind:    kind,
		Message: message,
		Cause:   cause,
	})
}
