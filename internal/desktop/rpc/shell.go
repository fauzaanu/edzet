package rpc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"edzet/internal/model"
)

const (
	// ShellWSPath is the private WebSocket control channel between Go and the Electron main process.
	ShellWSPath = "/edzet-shell/ws"
	// ShellTokenHeader carries the per-process shell bridge secret on the WebSocket upgrade.
	ShellTokenHeader = "X-Edzet-Shell-Token"

	maxShellMessageBytes    = 16 << 20
	shellWriteTimeout       = 10 * time.Second
	shellWriteQueueSize     = 256
	shellNotifyQueueSize    = 256
	shellCloseGrace         = 2 * time.Second
	defaultShellCallTimeout = 30 * time.Second
)

// ShellRPCError represents an error returned by the remote Electron shell over ShellBridge.
type ShellRPCError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

func (e *ShellRPCError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return e.Code
	}
	return "shell RPC error"
}

// FileFilter describes a file extension filter for native Open/Save dialogs.
type FileFilter struct {
	Name       string   `json:"name"`
	Extensions []string `json:"extensions"`
}

// OpenFileDialogOptions configures an Electron native open file/directory dialog.
type OpenFileDialogOptions struct {
	Title                string       `json:"title,omitempty"`
	DefaultPath          string       `json:"defaultPath,omitempty"`
	Filters              []FileFilter `json:"filters,omitempty"`
	CanChooseFiles       bool         `json:"canChooseFiles,omitempty"`
	CanChooseDirectories bool         `json:"canChooseDirectories,omitempty"`
	CanCreateDirectories bool         `json:"canCreateDirectories,omitempty"`
	AllowMultiple        bool         `json:"allowMultiple,omitempty"`
}

// SaveFileDialogOptions configures an Electron native save file dialog.
type SaveFileDialogOptions struct {
	Title                string       `json:"title,omitempty"`
	DefaultPath          string       `json:"defaultPath,omitempty"`
	Filename             string       `json:"filename,omitempty"`
	Filters              []FileFilter `json:"filters,omitempty"`
	CanCreateDirectories bool         `json:"canCreateDirectories,omitempty"`
}

// DefaultBrowserStatus reports whether Edzet is currently registered
// as the operating system's default web browser.
type DefaultBrowserStatus struct {
	IsDefault bool   `json:"isDefault"`
	Supported bool   `json:"supported"`
	Platform  string `json:"platform"`
}

// SetDefaultBrowserResult reports the outcome of asking the OS to set Edzet
// Electron as the default web browser.
type SetDefaultBrowserResult struct {
	IsDefault      bool `json:"isDefault"`
	OpenedSettings bool `json:"openedSettings"`
}

type shellMessage struct {
	ID     string          `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *ShellRPCError  `json:"error,omitempty"`
}

type shellCallResponse struct {
	result json.RawMessage
	err    error
}

type shellNotificationItem struct {
	method string
	fn     func(json.RawMessage)
	params json.RawMessage
}

type shellNotifyQueue struct {
	ch chan shellNotificationItem
}

// ShellBridgeStats reports diagnostic drop counters and queue high-water marks for ShellBridge.
type ShellBridgeStats struct {
	DroppedInboundNotifications  uint64
	DroppedOutboundNotifications uint64
	InboundNotifyQueueHighWater  uint64
	OutboundNotifyQueueHighWater uint64
	OutboundPriorityHighWater    uint64
}

type activeShellConn struct {
	conn       *websocket.Conn
	connCtx    context.Context
	cancelConn context.CancelFunc
	bridge     *ShellBridge

	priorityCh chan []byte
	notifyCh   chan []byte
	closed     chan struct{}
	writerDone chan struct{}
	once       sync.Once
}

func newActiveShellConn(parentCtx context.Context, conn *websocket.Conn, bridge *ShellBridge) *activeShellConn {
	connCtx, cancelConn := context.WithCancel(parentCtx)
	ac := &activeShellConn{
		conn:       conn,
		connCtx:    connCtx,
		cancelConn: cancelConn,
		bridge:     bridge,
		priorityCh: make(chan []byte, shellWriteQueueSize),
		notifyCh:   make(chan []byte, shellWriteQueueSize),
		closed:     make(chan struct{}),
		writerDone: make(chan struct{}),
	}
	go ac.runWriter()
	return ac
}

func (c *activeShellConn) closeSignal() {
	c.once.Do(func() {
		c.cancelConn()
		close(c.closed)
	})
}

func (c *activeShellConn) runWriter() {
	defer close(c.writerDone)
	for {
		var payload []byte
		// Always drain priority frames (outbound Call requests and inbound request replies)
		// before fire-and-forget Notify frames so notifications never starve RPCs.
		select {
		case <-c.closed:
			return
		case payload = <-c.priorityCh:
		default:
			select {
			case <-c.closed:
				return
			case payload = <-c.priorityCh:
			case payload = <-c.notifyCh:
			}
		}

		// Use the connection-scoped context (never a per-call context) so a single
		// cancelled Call cannot trigger coder/websocket's ctx-cancel connection teardown.
		wCtx, cancel := context.WithTimeout(c.connCtx, shellWriteTimeout)
		err := c.conn.Write(wCtx, websocket.MessageText, payload)
		cancel()
		if err != nil {
			c.closeSignal()
			_ = c.conn.CloseNow()
			return
		}
	}
}

func (c *activeShellConn) writePriority(ctx context.Context, msg shellMessage) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	select {
	case <-c.closed:
		return &model.Error{Code: model.ErrUnavailable, Message: "Electron shell connection closed"}
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-c.closed:
		return &model.Error{Code: model.ErrUnavailable, Message: "Electron shell connection closed"}
	case <-ctx.Done():
		return ctx.Err()
	case c.priorityCh <- payload:
		if c.bridge != nil {
			qLen := len(c.priorityCh)
			if qLen == 0 {
				qLen = 1
			}
			updateHighWater(&c.bridge.outboundPrioHighWater, uint64(qLen))
		}
		return nil
	}
}

func (c *activeShellConn) writeNotify(msg shellMessage) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	select {
	case <-c.closed:
		return &model.Error{Code: model.ErrUnavailable, Message: "Electron shell connection closed"}
	default:
	}
	select {
	case c.notifyCh <- payload:
		if c.bridge != nil {
			qLen := len(c.notifyCh)
			if qLen == 0 {
				qLen = 1
			}
			updateHighWater(&c.bridge.outboundNotifyHighWater, uint64(qLen))
		}
		return nil
	default:
		// Non-blocking: evict oldest queued notification so latest state wins
		// without stalling callers (e.g. SyncRecorderTray inside recorder callbacks).
		if c.bridge != nil {
			updateHighWater(&c.bridge.outboundNotifyHighWater, uint64(cap(c.notifyCh)))
			total := c.bridge.droppedOutboundNotify.Add(1)
			if c.bridge.outboundDropWarn.allow(dropWarnInterval) {
				slog.Warn("shell bridge evicted outbound notification: queue full",
					"method", msg.Method,
					"dropped_total", total,
					"queue_cap", cap(c.notifyCh),
				)
			}
		}
		select {
		case <-c.notifyCh:
		default:
		}
		select {
		case c.notifyCh <- payload:
		default:
		}
		return nil
	}
}

// ShellRequestHandler handles an incoming JSON-RPC request from Electron to Go.
type ShellRequestHandler func(ctx context.Context, params json.RawMessage) (any, error)

// ShellNotificationHandler handles an incoming JSON-RPC notification from Electron to Go.
type ShellNotificationHandler func(params json.RawMessage)

// ShellBridge manages the authenticated full-duplex JSON-RPC WebSocket channel
// between Go and the Electron main process.
type ShellBridge struct {
	tokenHex string

	nextID atomic.Uint64

	droppedInboundNotify    atomic.Uint64
	droppedOutboundNotify   atomic.Uint64
	inboundNotifyHighWater  atomic.Uint64
	outboundNotifyHighWater atomic.Uint64
	outboundPrioHighWater   atomic.Uint64

	inboundDropWarn  warnRateLimiter
	outboundDropWarn warnRateLimiter

	mu             sync.RWMutex
	closed         bool
	active         *activeShellConn
	connectedCh    chan struct{}
	pending        map[string]chan shellCallResponse
	reqHandlers    map[string]ShellRequestHandler
	notifyHandlers map[string]ShellNotificationHandler
	notifyQueues   map[string]*shellNotifyQueue

	notifyWG  sync.WaitGroup
	closeOnce sync.Once
}

// Stats returns a point-in-time snapshot of ShellBridge drop counters and queue high-water marks.
func (b *ShellBridge) Stats() ShellBridgeStats {
	return ShellBridgeStats{
		DroppedInboundNotifications:  b.droppedInboundNotify.Load(),
		DroppedOutboundNotifications: b.droppedOutboundNotify.Load(),
		InboundNotifyQueueHighWater:  b.inboundNotifyHighWater.Load(),
		OutboundNotifyQueueHighWater: b.outboundNotifyHighWater.Load(),
		OutboundPriorityHighWater:    b.outboundPrioHighWater.Load(),
	}
}

// NewShellBridge mints a fresh 32-byte hex authentication token and constructs a ShellBridge.
func NewShellBridge() (*ShellBridge, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "shell bridge token could not be created"}
	}
	b := &ShellBridge{
		tokenHex:       hex.EncodeToString(raw[:]),
		connectedCh:    make(chan struct{}),
		pending:        make(map[string]chan shellCallResponse),
		reqHandlers:    make(map[string]ShellRequestHandler),
		notifyHandlers: make(map[string]ShellNotificationHandler),
		notifyQueues:   make(map[string]*shellNotifyQueue),
	}
	return b, nil
}

// Token returns the per-process secret required in X-Edzet-Shell-Token.
func (b *ShellBridge) Token() string {
	return b.tokenHex
}

// Connected reports whether an Electron shell client is currently connected.
func (b *ShellBridge) Connected() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.active != nil && !b.closed
}

// WaitConnected blocks until the Electron shell connects, ctx expires, or the bridge closes.
func (b *ShellBridge) WaitConnected(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return errors.New("shell bridge is closed")
	}
	if b.active != nil {
		b.mu.RUnlock()
		return nil
	}
	ch := b.connectedCh
	b.mu.RUnlock()

	select {
	case <-ch:
		b.mu.RLock()
		closed := b.closed
		b.mu.RUnlock()
		if closed {
			return errors.New("shell bridge is closed")
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// HandleRequest registers a handler for Electron -> Go JSON-RPC requests.
func (b *ShellBridge) HandleRequest(method string, fn func(ctx context.Context, params json.RawMessage) (any, error)) {
	b.mu.Lock()
	if fn == nil {
		delete(b.reqHandlers, method)
	} else {
		b.reqHandlers[method] = fn
	}
	b.mu.Unlock()
}

// HandleNotification registers a handler for Electron -> Go JSON-RPC notifications.
func (b *ShellBridge) HandleNotification(method string, fn func(params json.RawMessage)) {
	b.mu.Lock()
	if fn == nil {
		delete(b.notifyHandlers, method)
	} else {
		b.notifyHandlers[method] = fn
	}
	b.mu.Unlock()
}

// Call invokes a JSON-RPC method on the connected Electron shell and decodes the
// result into resultOut (when non-nil).
func (b *ShellBridge) Call(ctx context.Context, method string, params any, resultOut any) error {
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), defaultShellCallTimeout)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	var rawParams json.RawMessage
	if params != nil {
		encoded, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("marshal shell call params for %s: %w", method, err)
		}
		rawParams = encoded
	}

	id := "go-" + strconv.FormatUint(b.nextID.Add(1), 10)
	respCh := make(chan shellCallResponse, 1)

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return &model.Error{Code: model.ErrUnavailable, Message: "shell bridge is closed"}
	}
	conn := b.active
	if conn == nil {
		b.mu.Unlock()
		return &model.Error{Code: model.ErrUnavailable, Message: "Electron shell is not connected"}
	}
	b.pending[id] = respCh
	b.mu.Unlock()

	cleanup := func() {
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
	}

	if err := conn.writePriority(ctx, shellMessage{
		ID:     id,
		Method: method,
		Params: rawParams,
	}); err != nil {
		cleanup()
		return fmt.Errorf("send shell call %s: %w", method, err)
	}

	select {
	case resp := <-respCh:
		if resp.err != nil {
			return resp.err
		}
		if resultOut != nil && len(resp.result) > 0 && string(resp.result) != "null" {
			if err := json.Unmarshal(resp.result, resultOut); err != nil {
				return fmt.Errorf("decode shell call %s result: %w", method, err)
			}
		}
		return nil
	case <-conn.closed:
		cleanup()
		return &model.Error{Code: model.ErrUnavailable, Message: "Electron shell connection closed"}
	case <-ctx.Done():
		cleanup()
		return ctx.Err()
	}
}

// Notify sends a one-way JSON-RPC notification from Go to the connected Electron shell.
func (b *ShellBridge) Notify(method string, params any) error {
	var rawParams json.RawMessage
	if params != nil {
		encoded, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("marshal shell notification params for %s: %w", method, err)
		}
		rawParams = encoded
	}

	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return &model.Error{Code: model.ErrUnavailable, Message: "shell bridge is closed"}
	}
	conn := b.active
	b.mu.RUnlock()
	if conn == nil {
		return &model.Error{Code: model.ErrUnavailable, Message: "Electron shell is not connected"}
	}

	return conn.writeNotify(shellMessage{
		Method: method,
		Params: rawParams,
	})
}

// ServeHTTP authenticates and serves GET /edzet-shell/ws.
func (b *ShellBridge) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	presented := r.Header.Get(ShellTokenHeader)
	if subtle.ConstantTimeCompare([]byte(presented), []byte(b.tokenHex)) != 1 {
		writeRPCError(rw, http.StatusForbidden, "Error", "invalid shell bridge token", nil)
		return
	}

	wsConn, err := websocket.Accept(rw, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	wsConn.SetReadLimit(maxShellMessageBytes)

	ac := newActiveShellConn(r.Context(), wsConn, b)

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		ac.closeSignal()
		<-ac.writerDone
		_ = wsConn.CloseNow()
		return
	}
	prev := b.active
	b.active = ac
	// Wake anyone waiting on WaitConnected.
	select {
	case <-b.connectedCh:
	default:
		close(b.connectedCh)
	}
	b.mu.Unlock()

	if prev != nil {
		prev.closeSignal()
		_ = prev.conn.CloseNow()
	}

	defer func() {
		ac.closeSignal()
		b.mu.Lock()
		if b.active == ac {
			b.active = nil
			if !b.closed {
				b.connectedCh = make(chan struct{})
			}
			b.failPendingLocked(&model.Error{Code: model.ErrUnavailable, Message: "Electron shell disconnected"})
		}
		b.mu.Unlock()
		_ = wsConn.CloseNow()
		<-ac.writerDone
	}()

	for {
		_, data, err := wsConn.Read(r.Context())
		if err != nil {
			return
		}
		var msg shellMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch {
		case msg.Method != "" && msg.ID != "":
			go b.handleIncomingRequest(r.Context(), ac, msg)
		case msg.Method != "":
			b.dispatchNotification(msg.Method, msg.Params)
		case msg.ID != "":
			b.deliverResponse(msg)
		}
	}
}

func (b *ShellBridge) handleIncomingRequest(ctx context.Context, ac *activeShellConn, msg shellMessage) {
	b.mu.RLock()
	handler := b.reqHandlers[msg.Method]
	b.mu.RUnlock()

	if handler == nil {
		_ = ac.writePriority(ctx, shellMessage{
			ID: msg.ID,
			Error: &ShellRPCError{
				Code:    "method_not_found",
				Message: "unknown shell request method: " + msg.Method,
			},
		})
		return
	}

	res, err := func() (result any, callErr error) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("shell bridge request handler panicked",
					"method", msg.Method,
					"panic", r,
					"stack", string(debug.Stack()),
				)
				result = nil
				callErr = fmt.Errorf("panic handling shell request %s", msg.Method)
			}
		}()
		return handler(ctx, msg.Params)
	}()

	if err != nil {
		code := ""
		var domain *model.Error
		if errors.As(err, &domain) {
			code = string(domain.Code)
		}
		_ = ac.writePriority(ctx, shellMessage{
			ID: msg.ID,
			Error: &ShellRPCError{
				Code:    code,
				Message: err.Error(),
			},
		})
		return
	}

	var rawResult json.RawMessage
	if res != nil {
		encoded, mErr := json.Marshal(res)
		if mErr != nil {
			_ = ac.writePriority(ctx, shellMessage{
				ID: msg.ID,
				Error: &ShellRPCError{
					Code:    "internal",
					Message: "failed to encode shell response: " + mErr.Error(),
				},
			})
			return
		}
		rawResult = encoded
	} else {
		rawResult = json.RawMessage("null")
	}

	_ = ac.writePriority(ctx, shellMessage{
		ID:     msg.ID,
		Result: rawResult,
	})
}

func (b *ShellBridge) dispatchNotification(method string, params json.RawMessage) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	handler := b.notifyHandlers[method]
	if handler == nil {
		b.mu.Unlock()
		return
	}
	q := b.notifyQueues[method]
	if q == nil {
		q = &shellNotifyQueue{ch: make(chan shellNotificationItem, shellNotifyQueueSize)}
		b.notifyQueues[method] = q
		b.notifyWG.Add(1)
		go b.runMethodNotificationWorker(q)
	}
	copied := make(json.RawMessage, len(params))
	copy(copied, params)
	queued := false
	qLen := 0
	qCap := cap(q.ch)
	select {
	case q.ch <- shellNotificationItem{method: method, fn: handler, params: copied}:
		queued = true
		qLen = len(q.ch)
		if qLen == 0 {
			qLen = 1
		}
	default:
	}
	b.mu.Unlock()
	if queued {
		updateHighWater(&b.inboundNotifyHighWater, uint64(qLen))
		return
	}
	// Never block the WS read loop or spawn unbounded goroutines when a
	// method's ordered queue is saturated: drop and record diagnostics.
	updateHighWater(&b.inboundNotifyHighWater, uint64(qCap))
	total := b.droppedInboundNotify.Add(1)
	if b.inboundDropWarn.allow(dropWarnInterval) {
		slog.Warn("shell bridge dropped inbound notification: queue full",
			"method", method,
			"dropped_total", total,
			"queue_cap", qCap,
		)
	}
}

func (b *ShellBridge) runMethodNotificationWorker(q *shellNotifyQueue) {
	defer b.notifyWG.Done()
	for item := range q.ch {
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("shell bridge notification handler panicked",
						"method", item.method,
						"panic", r,
						"stack", string(debug.Stack()),
					)
				}
			}()
			item.fn(item.params)
		}()
	}
}

func (b *ShellBridge) deliverResponse(msg shellMessage) {
	b.mu.Lock()
	ch, ok := b.pending[msg.ID]
	if ok {
		delete(b.pending, msg.ID)
	}
	b.mu.Unlock()
	if !ok {
		return
	}

	var resp shellCallResponse
	if msg.Error != nil {
		resp.err = msg.Error
	} else {
		resp.result = msg.Result
	}
	select {
	case ch <- resp:
	default:
	}
}

func (b *ShellBridge) failPendingLocked(err error) {
	for id, ch := range b.pending {
		delete(b.pending, id)
		select {
		case ch <- shellCallResponse{err: err}:
		default:
		}
	}
}

// Close shuts down the active shell connection and fails any in-flight calls.
func (b *ShellBridge) Close() error {
	b.closeOnce.Do(func() {
		b.mu.Lock()
		b.closed = true
		active := b.active
		b.active = nil
		b.failPendingLocked(&model.Error{Code: model.ErrUnavailable, Message: "shell bridge closed"})
		select {
		case <-b.connectedCh:
		default:
			close(b.connectedCh)
		}
		queues := make([]*shellNotifyQueue, 0, len(b.notifyQueues))
		for k, q := range b.notifyQueues {
			queues = append(queues, q)
			delete(b.notifyQueues, k)
		}
		for _, q := range queues {
			close(q.ch)
		}
		b.mu.Unlock()

		if active != nil {
			active.closeSignal()
			// CloseNow avoids coder/websocket's 5s synchronous close handshake wait
			// so server shutdown completes immediately even if the peer is already exiting.
			_ = active.conn.CloseNow()
		}
		done := make(chan struct{})
		go func() {
			b.notifyWG.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(shellCloseGrace):
		}
	})
	return nil
}

// Convenience methods for native Electron shell operations.

// OpenFileDialog asks Electron to show a native open file/folder dialog.
// Returns an empty slice without error when the user cancels the dialog.
// Unlike short control RPCs, interactive file pickers must not inherit
// defaultShellCallTimeout; pass a caller context so cancellation/disconnect
// aborts promptly while leaving active user browsing unbounded.
func (b *ShellBridge) OpenFileDialog(ctx context.Context, opts OpenFileDialogOptions) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var resp struct {
		Paths    []string `json:"paths"`
		Path     string   `json:"path"`
		Canceled bool     `json:"canceled"`
		Busy     bool     `json:"busy"`
		Error    string   `json:"error"`
	}
	if err := b.Call(ctx, "dialog.openFile", opts, &resp); err != nil {
		return nil, err
	}
	if resp.Busy {
		msg := strings.TrimSpace(resp.Error)
		if msg == "" {
			msg = "another file dialog is already open"
		}
		return nil, &ShellRPCError{Code: "dialog_busy", Message: msg}
	}
	if resp.Canceled {
		return nil, nil
	}
	if len(resp.Paths) > 0 {
		return resp.Paths, nil
	}
	if strings.TrimSpace(resp.Path) != "" {
		return []string{resp.Path}, nil
	}
	return nil, nil
}

// SaveFileDialog asks Electron to show a native save file dialog.
// Returns "" without error when the user cancels the dialog.
// Interactive save dialogs do not inherit defaultShellCallTimeout when ctx is
// nil; caller cancellation or shell disconnect aborts immediately.
func (b *ShellBridge) SaveFileDialog(ctx context.Context, opts SaveFileDialogOptions) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var resp struct {
		Path     string `json:"path"`
		Canceled bool   `json:"canceled"`
		Busy     bool   `json:"busy"`
		Error    string `json:"error"`
	}
	if err := b.Call(ctx, "dialog.saveFile", opts, &resp); err != nil {
		return "", err
	}
	if resp.Busy {
		msg := strings.TrimSpace(resp.Error)
		if msg == "" {
			msg = "another file dialog is already open"
		}
		return "", &ShellRPCError{Code: "dialog_busy", Message: msg}
	}
	if resp.Canceled {
		return "", nil
	}
	return resp.Path, nil
}

// OpenExternal opens targetURL in the user's default OS browser via Electron shell.
func (b *ShellBridge) OpenExternal(ctx context.Context, targetURL string) error {
	return b.Call(ctx, "shell.openExternal", map[string]string{"url": targetURL}, nil)
}

// GetDefaultBrowserStatus asks Electron whether Edzet is currently registered
// as the OS default browser for http and https URLs.
func (b *ShellBridge) GetDefaultBrowserStatus(ctx context.Context) (DefaultBrowserStatus, error) {
	var res DefaultBrowserStatus
	if err := b.Call(ctx, "shell.getDefaultBrowserStatus", nil, &res); err != nil {
		return DefaultBrowserStatus{}, err
	}
	return res, nil
}

// SetAsDefaultBrowser asks Electron to register Edzet as the OS default browser.
func (b *ShellBridge) SetAsDefaultBrowser(ctx context.Context) (SetDefaultBrowserResult, error) {
	var res SetDefaultBrowserResult
	if err := b.Call(ctx, "shell.setAsDefaultBrowser", nil, &res); err != nil {
		return SetDefaultBrowserResult{}, err
	}
	return res, nil
}

// PrintHTML asks Electron to render html in a hidden print host and show the
// native print dialog.
func (b *ShellBridge) PrintHTML(ctx context.Context, html string) error {
	return b.Call(ctx, "print.html", map[string]string{"html": html}, nil)
}

// ShowWindow raises and focuses the main Electron window.
func (b *ShellBridge) ShowWindow(ctx context.Context) error {
	return b.Call(ctx, "window.show", nil, nil)
}

// HideWindow hides the main Electron window.
func (b *ShellBridge) HideWindow(ctx context.Context) error {
	return b.Call(ctx, "window.hide", nil, nil)
}

// CloseWindow closes the main Electron window.
func (b *ShellBridge) CloseWindow(ctx context.Context) error {
	return b.Call(ctx, "window.close", nil, nil)
}

// QuitApp requests the Electron main process to quit cleanly.
func (b *ShellBridge) QuitApp(ctx context.Context) error {
	return b.Call(ctx, "app.quit", nil, nil)
}
