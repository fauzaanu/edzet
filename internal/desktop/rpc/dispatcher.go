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
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"edzet/internal/model"
)

const (
	// RPCCallPath is the HTTP endpoint for calling registered Go service methods.
	RPCCallPath = "/edzet-rpc/call"
	// MaxRPCBodyBytes caps RPC request bodies at 72 MiB so base64-encoded
	// exports up to 50 MiB raw (~66.7 MiB base64 plus JSON envelope) succeed.
	MaxRPCBodyBytes = 72 << 20
	// DefaultSlowRPCThreshold is the duration above which an RPC call emits a warning log.
	DefaultSlowRPCThreshold = 100 * time.Millisecond
)

var (
	contextType = reflect.TypeFor[context.Context]()
	errorType   = reflect.TypeFor[error]()
)

// TypedHandler invokes a single RPC method using compile-time typed argument
// decoding and direct Go method dispatch (no runtime reflection).
type TypedHandler func(ctx context.Context, args []json.RawMessage) (any, error)

// ArgError marks an argument-count or JSON decoding failure returned by a
// TypedHandler so the dispatcher maps it to HTTP 400 / TypeError without
// running MarshalError or counting it as a service invocation.
type ArgError struct {
	Err error
}

func (e *ArgError) Error() string {
	if e == nil || e.Err == nil {
		return "invalid RPC argument"
	}
	return e.Err.Error()
}

func (e *ArgError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// CheckMaxArgs verifies that len(rawArgs) <= maxArgs, returning an *ArgError
// with the exact dispatcher message format otherwise.
func CheckMaxArgs(rawArgs []json.RawMessage, maxArgs int, serviceName, methodName string) error {
	if len(rawArgs) > maxArgs {
		return &ArgError{Err: fmt.Errorf("too many arguments for %s.%s: got %d, want at most %d", serviceName, methodName, len(rawArgs), maxArgs)}
	}
	return nil
}

// DecodeArg unmarshals rawArgs[index] into a value of type T. Omitted or
// whitespace-only arguments evaluate to the zero value of T. Decode failures
// return an *ArgError matching the reflect dispatcher's exact error message.
func DecodeArg[T any](rawArgs []json.RawMessage, index int, serviceName, methodName string) (T, error) {
	var v T
	if index >= len(rawArgs) {
		return v, nil
	}
	trimmed := bytes.TrimSpace(rawArgs[index])
	if len(trimmed) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return v, &ArgError{Err: fmt.Errorf("invalid argument %d for %s.%s: %w", index, serviceName, methodName, err)}
	}
	return v, nil
}

type boundMethod struct {
	method       reflect.Method
	takesContext bool
	paramTypes   []reflect.Type
	isVariadic   bool
}

type registeredService struct {
	name         string
	receiver     reflect.Value
	methods      map[string]*boundMethod
	typedMethods map[string]TypedHandler
}

type callRequest struct {
	Service string            `json:"service"`
	Method  string            `json:"method"`
	Args    []json.RawMessage `json:"args"`
}

// RPCError represents a structured RPC error envelope shared by HTTP POST
// /edzet-rpc/call and multiplexed WebSocket rpc_res frames.
type RPCError struct {
	Status  int             `json:"-"`
	Kind    string          `json:"kind"`
	Message string          `json:"message"`
	Cause   json.RawMessage `json:"cause,omitempty"`
}

type rpcErrorResponse = RPCError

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

// RegisterTypedMethod registers a compile-time typed handler for serviceName.methodName,
// bypassing runtime reflection on the call hot path.
func (d *Dispatcher) RegisterTypedMethod(serviceName, methodName string, handler TypedHandler) error {
	serviceName = strings.TrimSpace(serviceName)
	methodName = strings.TrimSpace(methodName)
	if serviceName == "" {
		return errors.New("rpc: service name cannot be empty")
	}
	if methodName == "" {
		return errors.New("rpc: method name cannot be empty")
	}
	if handler == nil {
		return errors.New("rpc: typed handler cannot be nil")
	}

	d.mu.Lock()
	svc, ok := d.services[serviceName]
	if !ok {
		svc = &registeredService{
			name:         serviceName,
			typedMethods: make(map[string]TypedHandler),
		}
		d.services[serviceName] = svc
	} else if svc.typedMethods == nil {
		svc.typedMethods = make(map[string]TypedHandler)
	}
	svc.typedMethods[methodName] = handler
	d.mu.Unlock()
	return nil
}

// RegisterTypedService registers a map of compile-time typed handlers under serviceName.
func (d *Dispatcher) RegisterTypedService(serviceName string, methods map[string]TypedHandler) error {
	serviceName = strings.TrimSpace(serviceName)
	if serviceName == "" {
		return errors.New("rpc: service name cannot be empty")
	}
	if len(methods) == 0 {
		return errors.New("rpc: typed service must register at least one method")
	}
	copied := make(map[string]TypedHandler, len(methods))
	for methodName, handler := range methods {
		trimmed := strings.TrimSpace(methodName)
		if trimmed == "" {
			return errors.New("rpc: method name cannot be empty")
		}
		if handler == nil {
			return fmt.Errorf("rpc: typed handler for %s.%s cannot be nil", serviceName, trimmed)
		}
		copied[trimmed] = handler
	}

	d.mu.Lock()
	d.services[serviceName] = &registeredService{
		name:         serviceName,
		typedMethods: copied,
	}
	d.mu.Unlock()
	return nil
}

// HasTypedMethod reports whether serviceName.methodName is registered on the
// compile-time typed fast path.
func (d *Dispatcher) HasTypedMethod(serviceName, methodName string) bool {
	d.mu.RLock()
	svc, ok := d.services[serviceName]
	var exists bool
	if ok && svc.typedMethods != nil {
		_, exists = svc.typedMethods[methodName]
	}
	d.mu.RUnlock()
	return exists
}

// TypedMethods returns the sorted names of all typed methods registered for serviceName.
func (d *Dispatcher) TypedMethods(serviceName string) []string {
	d.mu.RLock()
	svc, ok := d.services[serviceName]
	var out []string
	if ok && len(svc.typedMethods) > 0 {
		out = make([]string, 0, len(svc.typedMethods))
		for name := range svc.typedMethods {
			out = append(out, name)
		}
	}
	d.mu.RUnlock()
	sort.Strings(out)
	return out
}

// Call invokes a registered RPC method (preferring the compile-time typed handler
// when registered, and falling back to reflection otherwise) and returns either
// the serialized JSON result payload or a structured RPCError.
func (d *Dispatcher) Call(ctx context.Context, service, method string, rawArgs []json.RawMessage) (json.RawMessage, *RPCError) {
	if strings.TrimSpace(service) == "" || strings.TrimSpace(method) == "" {
		return nil, &RPCError{
			Status:  http.StatusBadRequest,
			Kind:    "TypeError",
			Message: "RPC request must specify service and method",
		}
	}

	d.mu.RLock()
	svc, ok := d.services[service]
	var (
		th       TypedHandler
		bm       *boundMethod
		receiver reflect.Value
	)
	if ok {
		if svc.typedMethods != nil {
			th = svc.typedMethods[method]
		}
		if th == nil && svc.methods != nil {
			bm = svc.methods[method]
			receiver = svc.receiver
		}
	}
	d.mu.RUnlock()

	if !ok {
		return nil, &RPCError{
			Status:  http.StatusNotFound,
			Kind:    "ReferenceError",
			Message: fmt.Sprintf("unknown service %q", service),
		}
	}
	if th == nil && bm == nil {
		return nil, &RPCError{
			Status:  http.StatusNotFound,
			Kind:    "ReferenceError",
			Message: fmt.Sprintf("unknown method %s.%s", service, method),
		}
	}

	if th != nil {
		callStart := time.Now()
		result, invokeErr := d.invokeTyped(service, method, th, ctx, rawArgs)
		var argErr *ArgError
		if errors.As(invokeErr, &argErr) {
			return nil, &RPCError{
				Status:  http.StatusBadRequest,
				Kind:    "TypeError",
				Message: argErr.Error(),
			}
		}
		d.totalCalls.Add(1)
		elapsed := time.Since(callStart)
		if threshold := time.Duration(d.slowThresholdNs.Load()); threshold > 0 && elapsed > threshold {
			d.slowCalls.Add(1)
			slog.Warn("slow RPC call", "service", service, "method", method, "duration", elapsed)
		}
		if invokeErr != nil {
			return nil, d.buildMethodError(invokeErr)
		}
		if result == nil {
			return json.RawMessage("null"), nil
		}
		payload, err := json.Marshal(result)
		if err != nil {
			return nil, d.buildMethodError(fmt.Errorf("marshal RPC response: %w", err))
		}
		return json.RawMessage(payload), nil
	}

	callArgs, argErr := buildCallArgs(ctx, receiver, bm, rawArgs, service)
	if argErr != nil {
		return nil, &RPCError{
			Status:  http.StatusBadRequest,
			Kind:    "TypeError",
			Message: argErr.Error(),
		}
	}

	d.totalCalls.Add(1)
	callStart := time.Now()
	result, hasResult, invokeErr := d.invokeMethod(service, bm, callArgs)
	elapsed := time.Since(callStart)
	if threshold := time.Duration(d.slowThresholdNs.Load()); threshold > 0 && elapsed > threshold {
		d.slowCalls.Add(1)
		slog.Warn("slow RPC call", "service", service, "method", method, "duration", elapsed)
	}
	if invokeErr != nil {
		return nil, d.buildMethodError(invokeErr)
	}
	if !hasResult {
		return json.RawMessage("null"), nil
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return nil, d.buildMethodError(fmt.Errorf("marshal RPC response: %w", err))
	}
	return json.RawMessage(payload), nil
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
			writeRPCError(rw, http.StatusRequestEntityTooLarge, "Error", "RPC request body exceeds 72 MiB limit", nil)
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

	payload, rpcErr := d.Call(r.Context(), req.Service, req.Method, req.Args)
	if rpcErr != nil {
		status := rpcErr.Status
		if status == 0 {
			status = http.StatusInternalServerError
		}
		writeRPCError(rw, status, rpcErr.Kind, rpcErr.Message, rpcErr.Cause)
		return
	}

	rw.Header().Set("Content-Type", "application/json")
	rw.Header().Set("Cache-Control", "no-store")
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

func (d *Dispatcher) invokeTyped(serviceName, methodName string, handler TypedHandler, ctx context.Context, rawArgs []json.RawMessage) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			d.panics.Add(1)
			slog.Error("rpc method panicked",
				"service", serviceName,
				"method", methodName,
				"panic", r,
				"stack", string(debug.Stack()),
			)
			result = nil
			err = &model.Error{
				Code:    model.ErrUnavailable,
				Message: fmt.Sprintf("internal error invoking %s", methodName),
			}
		}
	}()
	return handler(ctx, rawArgs)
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

func (d *Dispatcher) buildMethodError(err error) *RPCError {
	var causeBytes []byte
	if d.marshalError != nil {
		causeBytes = d.marshalError(err)
	}
	if len(causeBytes) == 0 || !json.Valid(causeBytes) {
		causeBytes = defaultMarshalError(err)
	}

	message := extractErrorMessage(causeBytes, err.Error())
	return &RPCError{
		Status:  http.StatusInternalServerError,
		Kind:    "RuntimeError",
		Message: message,
		Cause:   json.RawMessage(causeBytes),
	}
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
