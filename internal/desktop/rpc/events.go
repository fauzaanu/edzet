package rpc

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	// RPCEventsPath is the WebSocket endpoint for bidirectional frontend/Go events
	// and multiplexed small RPC calls.
	RPCEventsPath = "/edzet-rpc/events"

	// MaxWSRPCFrameBytes caps inbound WebSocket rpc_req frames at 256 KiB.
	// Larger RPC payloads automatically travel over HTTP POST /edzet-rpc/call.
	MaxWSRPCFrameBytes = 256 << 10

	eventAuthTimeout       = 5 * time.Second
	eventWriteTimeout      = 5 * time.Second
	eventRPCResQueueSize   = 1024
	eventPriorityQueueSize = 2048
	eventStreamQueueSize   = 2048
	eventInboundQueueSize  = 256
	wsRPCMaxWorkers        = 64
	wsRPCQueueSize         = 256
	eventShutdownGrace     = 2 * time.Second
	maxEventMessageBytes   = 16 << 20
	dropWarnInterval       = 5 * time.Second
)

// warnRateLimiter bounds high-frequency drop warnings to at most one log per interval.
type warnRateLimiter struct {
	lastUnixNano atomic.Int64
}

func (l *warnRateLimiter) allow(interval time.Duration) bool {
	now := time.Now().UnixNano()
	for {
		prev := l.lastUnixNano.Load()
		if prev != 0 && now-prev < int64(interval) {
			return false
		}
		if l.lastUnixNano.CompareAndSwap(prev, now) {
			return true
		}
	}
}

func updateHighWater(target *atomic.Uint64, val uint64) {
	for {
		cur := target.Load()
		if val <= cur {
			return
		}
		if target.CompareAndSwap(cur, val) {
			return
		}
	}
}

// EventHubStats reports diagnostic drop counters and queue high-water marks for EventHub.
type EventHubStats struct {
	DroppedPriority        uint64
	DroppedStream          uint64
	DroppedInbound         uint64
	PriorityQueueHighWater uint64
	StreamQueueHighWater   uint64
	InboundQueueHighWater  uint64
}

// TokenVerifier validates a presented core capability token in constant time.
// *desktop.CoreGate implements this interface via VerifyToken.
type TokenVerifier interface {
	VerifyToken(presented string) bool
}

// coreContextProvider is optionally implemented by TokenVerifier (specifically
// *desktop.CoreGate) so authenticated WebSocket RPC calls receive the same
// core-verified context as HTTP POST /edzet-rpc/call.
type coreContextProvider interface {
	WithCore(context.Context) context.Context
}

// EventStreamClassifier reports whether an outbound event is a high-frequency
// non-terminal streaming frame that should use the lower-priority stream lane
// so it can never head-of-line block or drop critical lifecycle/control events.
type EventStreamClassifier func(name string, payload any) bool

// Event represents a bidirectional desktop event exchanged between Go and
// authenticated renderer windows.
type Event struct {
	Name   string `json:"name"`
	Data   any    `json:"data,omitempty"`
	Sender string `json:"sender,omitempty"`
}

type eventAuthFrame struct {
	Type       string `json:"type"`
	Token      string `json:"token"`
	WindowName string `json:"windowName"`
}

type wsInboundHeader struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type wsInboundFrame struct {
	Type   string            `json:"type"`
	Name   string            `json:"name"`
	Data   any               `json:"data"`
	ID     string            `json:"id"`
	Method string            `json:"method"`
	Args   []json.RawMessage `json:"args"`
}

type wsRPCResponseFrame struct {
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *RPCError       `json:"error,omitempty"`
}

type eventOutboundFrame struct {
	Type string `json:"type"`
	Name string `json:"name,omitempty"`
	Data any    `json:"data,omitempty"`
}

// byteRing is a bounded FIFO ring buffer of serialized frames.
type byteRing struct {
	buf  [][]byte
	head int
	size int
	max  int
}

func newByteRing(maxSize int) byteRing {
	return byteRing{max: maxSize}
}

func (r *byteRing) len() int { return r.size }

func (r *byteRing) push(item []byte, evictOldest bool) (enqueued bool, evicted bool) {
	if r.max <= 0 {
		return false, false
	}
	if r.buf == nil {
		initial := min(r.max, 32)
		r.buf = make([][]byte, initial)
	}
	if r.size == len(r.buf) && len(r.buf) < r.max {
		newCap := min(len(r.buf)*2, r.max)
		grown := make([][]byte, newCap)
		for i := range r.size {
			grown[i] = r.buf[(r.head+i)%len(r.buf)]
		}
		r.buf = grown
		r.head = 0
	}
	if r.size == r.max {
		if !evictOldest {
			return false, false
		}
		r.buf[r.head] = item
		r.head = (r.head + 1) % len(r.buf)
		return true, true
	}
	tail := (r.head + r.size) % len(r.buf)
	r.buf[tail] = item
	r.size++
	return true, false
}

func (r *byteRing) pop() ([]byte, bool) {
	if r.size == 0 {
		return nil, false
	}
	item := r.buf[r.head]
	r.buf[r.head] = nil
	r.head = (r.head + 1) % len(r.buf)
	r.size--
	return item, true
}

type eventClient struct {
	id         uint64
	windowName string
	conn       *websocket.Conn
	hub        *EventHub

	qMu      sync.Mutex
	rpcRes   byteRing
	priority byteRing
	stream   byteRing
	qClosed  bool
	wake     chan struct{}

	done        chan struct{}
	cancelWrite context.CancelFunc
	closeOnce   sync.Once
}

func (c *eventClient) enqueueRPCResponse(frame []byte) {
	c.qMu.Lock()
	if c.qClosed {
		c.qMu.Unlock()
		return
	}
	c.rpcRes.push(frame, false)
	c.qMu.Unlock()

	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *eventClient) enqueue(name string, frame []byte, isStream bool) {
	c.qMu.Lock()
	if c.qClosed {
		c.qMu.Unlock()
		return
	}
	var (
		droppedPriority bool
		evictedStream   bool
		qLen            int
	)
	if isStream {
		// Under extreme streaming bursts, evict oldest stream frame so the
		// client catches up on freshest state without ever dropping priority events.
		_, evictedStream = c.stream.push(frame, true)
		qLen = c.stream.len()
	} else {
		// Drop only if a wedged client completely fills the 2048-slot priority queue.
		enqueued, _ := c.priority.push(frame, false)
		droppedPriority = !enqueued
		qLen = c.priority.len()
	}
	c.qMu.Unlock()

	if c.hub != nil {
		if isStream {
			updateHighWater(&c.hub.streamQueueHighWater, uint64(qLen))
			if evictedStream {
				total := c.hub.droppedStream.Add(1)
				if c.hub.streamDropWarn.allow(dropWarnInterval) {
					slog.Warn("rpc event hub evicted oldest outbound stream event: queue full",
						"event", name,
						"window", c.windowName,
						"dropped_total", total,
						"queue_cap", eventStreamQueueSize,
					)
				}
			}
		} else {
			updateHighWater(&c.hub.priorityQueueHighWater, uint64(qLen))
			if droppedPriority {
				total := c.hub.droppedPriority.Add(1)
				if c.hub.priorityDropWarn.allow(dropWarnInterval) {
					slog.Warn("rpc event hub dropped outbound priority event: queue full",
						"event", name,
						"window", c.windowName,
						"dropped_total", total,
						"queue_cap", eventPriorityQueueSize,
					)
				}
			}
		}
	}

	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *eventClient) nextFrame() ([]byte, bool) {
	c.qMu.Lock()
	defer c.qMu.Unlock()
	if msg, ok := c.rpcRes.pop(); ok {
		return msg, true
	}
	if msg, ok := c.priority.pop(); ok {
		return msg, true
	}
	if msg, ok := c.stream.pop(); ok {
		return msg, true
	}
	return nil, false
}

func (c *eventClient) closeDone() {
	c.closeOnce.Do(func() {
		c.qMu.Lock()
		c.qClosed = true
		c.qMu.Unlock()
		if c.cancelWrite != nil {
			c.cancelWrite()
		}
		close(c.done)
	})
}

type eventListener struct {
	id uint64
	fn func(Event)
}

// EventHub broadcasts Go events to authenticated renderer WebSocket clients,
// dispatches inbound renderer events to Go-side On subscribers, and optionally
// multiplexes small RPC calls over the same authenticated WebSocket.
type EventHub struct {
	verifier   TokenVerifier
	dispatcher atomic.Pointer[Dispatcher]

	nextID atomic.Uint64

	droppedPriority        atomic.Uint64
	droppedStream          atomic.Uint64
	droppedInbound         atomic.Uint64
	priorityQueueHighWater atomic.Uint64
	streamQueueHighWater   atomic.Uint64
	inboundQueueHighWater  atomic.Uint64

	priorityDropWarn warnRateLimiter
	streamDropWarn   warnRateLimiter
	inboundDropWarn  warnRateLimiter

	mu         sync.RWMutex
	closed     bool
	clients    map[uint64]*eventClient
	listeners  map[string][]eventListener
	classifier EventStreamClassifier
}

// Stats returns a point-in-time snapshot of EventHub drop counters and queue high-water marks.
func (h *EventHub) Stats() EventHubStats {
	return EventHubStats{
		DroppedPriority:        h.droppedPriority.Load(),
		DroppedStream:          h.droppedStream.Load(),
		DroppedInbound:         h.droppedInbound.Load(),
		PriorityQueueHighWater: h.priorityQueueHighWater.Load(),
		StreamQueueHighWater:   h.streamQueueHighWater.Load(),
		InboundQueueHighWater:  h.inboundQueueHighWater.Load(),
	}
}

// NewEventHub creates an EventHub authenticated against verifier.
func NewEventHub(verifier TokenVerifier) *EventHub {
	return &EventHub{
		verifier:   verifier,
		clients:    make(map[uint64]*eventClient),
		listeners:  make(map[string][]eventListener),
		classifier: defaultEventStreamClassifier,
	}
}

// SetDispatcher attaches an RPC Dispatcher so authenticated WebSocket clients
// can multiplex rpc_req / rpc_res / rpc_cancel frames on /edzet-rpc/events.
func (h *EventHub) SetDispatcher(d *Dispatcher) {
	h.dispatcher.Store(d)
}

// SetStreamClassifier installs a custom predicate identifying high-frequency
// non-terminal streaming events that should use the lower-priority stream lane.
func (h *EventHub) SetStreamClassifier(fn EventStreamClassifier) {
	h.mu.Lock()
	if fn == nil {
		h.classifier = defaultEventStreamClassifier
	} else {
		h.classifier = fn
	}
	h.mu.Unlock()
}

func defaultEventStreamClassifier(name string, payload any) bool {
	if name != "ai:run" {
		return false
	}
	m, ok := payload.(map[string]any)
	if !ok {
		return false
	}
	kind, _ := m["kind"].(string)
	status, _ := m["status"].(string)
	return IsNonTerminalAIStream(kind, status)
}

// IsNonTerminalAIStream reports whether an ai:run event kind/status pair is a
// non-terminal streaming frame (as opposed to a terminal completion/cancel/error).
func IsNonTerminalAIStream(kind, status string) bool {
	switch kind {
	case "done", "completed", "failed", "cancelled", "error":
		return false
	case "status":
		return status == "" || status == "queued" || status == "running"
	default:
		return true
	}
}

// Emit broadcasts an event to all authenticated WebSocket clients and invokes
// Go-side listeners registered for name. Matches Wails event bus semantics by
// returning false (not cancelled).
func (h *EventHub) Emit(name string, data ...any) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	var payload any
	switch len(data) {
	case 0:
		payload = nil
	case 1:
		payload = data[0]
	default:
		payload = data
	}

	h.mu.RLock()
	hasClients := len(h.clients) > 0
	classifier := h.classifier
	h.mu.RUnlock()

	if hasClients {
		frameBytes, err := json.Marshal(eventOutboundFrame{
			Type: "event",
			Name: name,
			Data: payload,
		})
		if err == nil {
			isStream := classifier != nil && classifier(name, payload)
			h.broadcast(name, frameBytes, isStream)
		}
	}
	h.dispatchListeners(Event{Name: name, Data: payload})
	return false
}

// On subscribes fn to events matching name and returns an idempotent unsubscribe function.
func (h *EventHub) On(name string, fn func(Event)) func() {
	if strings.TrimSpace(name) == "" || fn == nil {
		return func() {}
	}
	id := h.nextID.Add(1)
	h.mu.Lock()
	h.listeners[name] = append(h.listeners[name], eventListener{id: id, fn: fn})
	h.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			h.mu.Lock()
			list := h.listeners[name]
			for i, l := range list {
				if l.id == id {
					list = append(list[:i], list[i+1:]...)
					break
				}
			}
			if len(list) == 0 {
				delete(h.listeners, name)
			} else {
				h.listeners[name] = list
			}
			h.mu.Unlock()
		})
	}
}

// ClientCount returns the number of currently authenticated WebSocket event clients.
func (h *EventHub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// Close closes all active event WebSocket connections.
func (h *EventHub) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	clients := make([]*eventClient, 0, len(h.clients))
	for _, c := range h.clients {
		clients = append(clients, c)
	}
	h.clients = make(map[uint64]*eventClient)
	h.mu.Unlock()

	for _, c := range clients {
		c.closeDone()
		// CloseNow tears down the WebSocket immediately without waiting up to
		// coder/websocket's 5s close-handshake timeout per client during shutdown.
		_ = c.conn.CloseNow()
	}
	return nil
}

// ServeHTTP handles GET /edzet-rpc/events WebSocket upgrades.
func (h *EventHub) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(rw, r, &websocket.AcceptOptions{
		OriginPatterns: []string{
			"127.0.0.1:*",
			"localhost:*",
			"[::1]:*",
		},
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(maxEventMessageBytes)

	authCtx, cancelAuth := context.WithTimeout(r.Context(), eventAuthTimeout)
	_, rawAuth, err := conn.Read(authCtx)
	cancelAuth()
	if err != nil {
		_ = conn.Close(websocket.StatusPolicyViolation, "authentication required")
		return
	}

	var auth eventAuthFrame
	if err := json.Unmarshal(rawAuth, &auth); err != nil || auth.Type != "auth" || h.verifier == nil || !h.verifier.VerifyToken(auth.Token) {
		_ = conn.Close(websocket.StatusPolicyViolation, "invalid core capability")
		return
	}

	readyBytes, _ := json.Marshal(eventOutboundFrame{Type: "ready"})
	readyCtx, cancelReady := context.WithTimeout(r.Context(), eventWriteTimeout)
	if err := conn.Write(readyCtx, websocket.MessageText, readyBytes); err != nil {
		cancelReady()
		_ = conn.Close(websocket.StatusInternalError, "failed to send ready frame")
		return
	}
	cancelReady()

	h.serveAuthenticatedClient(r, conn, auth.WindowName, h.verifier)
}

type wsRPCJob struct {
	id      string
	service string
	method  string
	args    []json.RawMessage
	ctx     context.Context
	cancel  context.CancelFunc
}

func (h *EventHub) serveAuthenticatedClient(r *http.Request, conn *websocket.Conn, windowName string, verifier TokenVerifier) {
	writeBaseCtx, cancelWrite := context.WithCancel(r.Context())
	client := &eventClient{
		id:          h.nextID.Add(1),
		windowName:  windowName,
		conn:        conn,
		hub:         h,
		rpcRes:      newByteRing(eventRPCResQueueSize),
		priority:    newByteRing(eventPriorityQueueSize),
		stream:      newByteRing(eventStreamQueueSize),
		wake:        make(chan struct{}, 1),
		done:        make(chan struct{}),
		cancelWrite: cancelWrite,
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		cancelWrite()
		_ = conn.CloseNow()
		return
	}
	h.clients[client.id] = client
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.clients, client.id)
		h.mu.Unlock()
		client.closeDone()
		_ = conn.CloseNow()
	}()

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			msg, ok := client.nextFrame()
			if !ok {
				select {
				case <-client.done:
					return
				case <-client.wake:
					continue
				}
			}
			select {
			case <-client.done:
				return
			default:
			}
			wCtx, cancel := context.WithTimeout(writeBaseCtx, eventWriteTimeout)
			writeErr := conn.Write(wCtx, websocket.MessageText, msg)
			cancel()
			if writeErr != nil {
				_ = conn.CloseNow()
				return
			}
		}
	}()

	// Dispatch inbound client->Go events on a dedicated ordered worker so a
	// slow or re-entrant listener can never stall conn.Read (or control frames).
	inboundCh := make(chan Event, eventInboundQueueSize)
	inboundDone := make(chan struct{})
	go func() {
		defer close(inboundDone)
		for ev := range inboundCh {
			h.dispatchListeners(ev)
		}
	}()

	// Bounded concurrent worker pool for multiplexed WS RPC calls.
	// Workers are spawned lazily on demand so idle connections keep zero RPC goroutines.
	rpcBaseCtx, cancelRPCs := context.WithCancel(r.Context())
	if provider, ok := verifier.(coreContextProvider); ok {
		rpcBaseCtx = provider.WithCore(rpcBaseCtx)
	}
	rpcQueue := make(chan wsRPCJob, wsRPCQueueSize)
	var (
		rpcWG        sync.WaitGroup
		poolMu       sync.Mutex
		idleWorkers  int
		totalWorkers int
		inFlightMu   sync.Mutex
		inFlight     = make(map[string]context.CancelFunc)
	)

	sendRPCError := func(id, kind, message string) {
		if id == "" {
			return
		}
		if raw, err := json.Marshal(wsRPCResponseFrame{
			Type: "rpc_res",
			ID:   id,
			Error: &RPCError{
				Kind:    kind,
				Message: message,
			},
		}); err == nil {
			client.enqueueRPCResponse(raw)
		}
	}

	runRPCWorker := func() {
		defer rpcWG.Done()
		for {
			poolMu.Lock()
			idleWorkers++
			poolMu.Unlock()
			job, ok := <-rpcQueue
			poolMu.Lock()
			idleWorkers--
			poolMu.Unlock()
			if !ok {
				return
			}

			func(j wsRPCJob) {
				defer func() {
					inFlightMu.Lock()
					delete(inFlight, j.id)
					inFlightMu.Unlock()
					j.cancel()
				}()
				if rpcBaseCtx.Err() != nil {
					return
				}
				disp := h.dispatcher.Load()
				res := wsRPCResponseFrame{
					Type: "rpc_res",
					ID:   j.id,
				}
				if disp == nil {
					res.Error = &RPCError{Kind: "Error", Message: "RPC dispatcher is not configured"}
				} else if j.ctx.Err() != nil {
					res.Error = disp.buildMethodError(j.ctx.Err())
				} else {
					payload, rpcErr := disp.Call(j.ctx, j.service, j.method, j.args)
					if rpcErr != nil {
						res.Error = rpcErr
					} else {
						res.Result = payload
					}
				}
				if rpcBaseCtx.Err() != nil {
					return
				}
				if raw, err := json.Marshal(res); err == nil {
					client.enqueueRPCResponse(raw)
				}
			}(job)
		}
	}

	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			break
		}

		// Enforce the 256 KiB cap on inbound WS RPC requests before decoding args,
		// while preserving the 16 MiB limit for event emit frames.
		if len(data) > MaxWSRPCFrameBytes {
			var hdr wsInboundHeader
			if err := json.Unmarshal(data, &hdr); err != nil {
				continue
			}
			if hdr.Type == "rpc_req" {
				sendRPCError(hdr.ID, "Error", "WS RPC request exceeds 256 KiB limit")
				continue
			}
		}

		var frame wsInboundFrame
		if err := json.Unmarshal(data, &frame); err != nil {
			continue
		}

		switch frame.Type {
		case "emit":
			if strings.TrimSpace(frame.Name) == "" {
				continue
			}
			ev := Event{
				Name:   frame.Name,
				Data:   frame.Data,
				Sender: client.windowName,
			}
			select {
			case inboundCh <- ev:
				qLen := len(inboundCh)
				if qLen == 0 {
					qLen = 1
				}
				updateHighWater(&h.inboundQueueHighWater, uint64(qLen))
			default:
				updateHighWater(&h.inboundQueueHighWater, uint64(cap(inboundCh)))
				total := h.droppedInbound.Add(1)
				if h.inboundDropWarn.allow(dropWarnInterval) {
					slog.Warn("rpc event hub dropped inbound event: queue full",
						"event", ev.Name,
						"window", client.windowName,
						"dropped_total", total,
						"queue_cap", cap(inboundCh),
					)
				}
			}

		case "rpc_req":
			id := strings.TrimSpace(frame.ID)
			if id == "" {
				continue
			}
			service, method, hasDot := strings.Cut(frame.Method, ".")
			service = strings.TrimSpace(service)
			method = strings.TrimSpace(method)
			if !hasDot || service == "" || method == "" {
				sendRPCError(id, "TypeError", "RPC request must specify service and method")
				continue
			}
			if h.dispatcher.Load() == nil {
				sendRPCError(id, "Error", "RPC dispatcher is not configured")
				continue
			}

			inFlightMu.Lock()
			if _, exists := inFlight[id]; exists {
				inFlightMu.Unlock()
				sendRPCError(id, "TypeError", "duplicate in-flight RPC request id")
				continue
			}
			reqCtx, reqCancel := context.WithCancel(rpcBaseCtx)
			inFlight[id] = reqCancel
			inFlightMu.Unlock()

			job := wsRPCJob{
				id:      id,
				service: service,
				method:  method,
				args:    frame.Args,
				ctx:     reqCtx,
				cancel:  reqCancel,
			}
			select {
			case rpcQueue <- job:
				poolMu.Lock()
				if idleWorkers == 0 && totalWorkers < wsRPCMaxWorkers {
					totalWorkers++
					rpcWG.Add(1)
					go runRPCWorker()
				}
				poolMu.Unlock()
			default:
				inFlightMu.Lock()
				delete(inFlight, id)
				inFlightMu.Unlock()
				reqCancel()
				sendRPCError(id, "Error", "too many concurrent WS RPC requests")
			}

		case "rpc_cancel":
			id := strings.TrimSpace(frame.ID)
			if id == "" {
				continue
			}
			inFlightMu.Lock()
			cancelFn := inFlight[id]
			inFlightMu.Unlock()
			if cancelFn != nil {
				cancelFn()
			}
		}
	}

	cancelRPCs()
	close(rpcQueue)
	client.closeDone()
	close(inboundCh)
	<-writerDone
	rpcDone := make(chan struct{})
	go func() {
		rpcWG.Wait()
		close(rpcDone)
	}()
	select {
	case <-inboundDone:
	case <-time.After(eventShutdownGrace):
	}
	select {
	case <-rpcDone:
	case <-time.After(eventShutdownGrace):
	}
}

func (h *EventHub) broadcast(name string, frameBytes []byte, isStream bool) {
	h.mu.RLock()
	clients := make([]*eventClient, 0, len(h.clients))
	for _, c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()

	for _, c := range clients {
		c.enqueue(name, frameBytes, isStream)
	}
}

func (h *EventHub) dispatchListeners(ev Event) {
	h.mu.RLock()
	src := h.listeners[ev.Name]
	var snapshot []func(Event)
	if len(src) > 0 {
		snapshot = make([]func(Event), len(src))
		for i, l := range src {
			snapshot[i] = l.fn
		}
	}
	h.mu.RUnlock()

	for _, fn := range snapshot {
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("rpc event listener panicked", "event", ev.Name, "panic", r, "stack", string(debug.Stack()))
				}
			}()
			fn(ev)
		}()
	}
}
