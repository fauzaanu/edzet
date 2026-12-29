package rpc

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	// RPCEventsPath is the WebSocket endpoint for bidirectional frontend/Go events.
	RPCEventsPath = "/edzet-rpc/events"

	eventAuthTimeout       = 5 * time.Second
	eventWriteTimeout      = 5 * time.Second
	eventPriorityQueueSize = 2048
	eventStreamQueueSize   = 2048
	eventInboundQueueSize  = 256
	eventShutdownGrace     = 2 * time.Second
	maxEventMessageBytes   = 16 << 20
)

// TokenVerifier validates a presented core capability token in constant time.
// *desktop.CoreGate implements this interface via VerifyToken.
type TokenVerifier interface {
	VerifyToken(presented string) bool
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

type eventInboundFrame struct {
	Type string `json:"type"`
	Name string `json:"name"`
	Data any    `json:"data"`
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

func (r *byteRing) push(item []byte, evictOldest bool) bool {
	if r.max <= 0 {
		return false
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
			return false
		}
		r.buf[r.head] = item
		r.head = (r.head + 1) % len(r.buf)
		return true
	}
	tail := (r.head + r.size) % len(r.buf)
	r.buf[tail] = item
	r.size++
	return true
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

	qMu      sync.Mutex
	priority byteRing
	stream   byteRing
	qClosed  bool
	wake     chan struct{}

	done        chan struct{}
	cancelWrite context.CancelFunc
	closeOnce   sync.Once
}

func (c *eventClient) enqueue(frame []byte, isStream bool) {
	c.qMu.Lock()
	if c.qClosed {
		c.qMu.Unlock()
		return
	}
	if isStream {
		// Under extreme streaming bursts, evict oldest stream frame so the
		// client catches up on freshest state without ever dropping priority events.
		c.stream.push(frame, true)
	} else {
		// Drop only if a wedged client completely fills the 2048-slot priority queue.
		c.priority.push(frame, false)
	}
	c.qMu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *eventClient) nextFrame() ([]byte, bool) {
	c.qMu.Lock()
	defer c.qMu.Unlock()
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

// EventHub broadcasts Go events to authenticated renderer WebSocket clients
// and dispatches inbound renderer events to Go-side On subscribers.
type EventHub struct {
	verifier TokenVerifier

	nextID atomic.Uint64

	mu         sync.RWMutex
	closed     bool
	clients    map[uint64]*eventClient
	listeners  map[string][]eventListener
	classifier EventStreamClassifier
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
			h.broadcast(frameBytes, isStream)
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
		_ = c.conn.Close(websocket.StatusGoingAway, "server shutting down")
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

	writeBaseCtx, cancelWrite := context.WithCancel(r.Context())
	client := &eventClient{
		id:          h.nextID.Add(1),
		windowName:  auth.WindowName,
		conn:        conn,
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
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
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
				_ = conn.Close(websocket.StatusGoingAway, "write failed")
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

	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			break
		}
		var frame eventInboundFrame
		if err := json.Unmarshal(data, &frame); err != nil {
			continue
		}
		if frame.Type == "emit" && strings.TrimSpace(frame.Name) != "" {
			ev := Event{
				Name:   frame.Name,
				Data:   frame.Data,
				Sender: client.windowName,
			}
			select {
			case inboundCh <- ev:
			default:
				go h.dispatchListeners(ev)
			}
		}
	}

	client.closeDone()
	close(inboundCh)
	<-writerDone
	select {
	case <-inboundDone:
	case <-time.After(eventShutdownGrace):
	}
}

func (h *EventHub) broadcast(frameBytes []byte, isStream bool) {
	h.mu.RLock()
	clients := make([]*eventClient, 0, len(h.clients))
	for _, c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()

	for _, c := range clients {
		c.enqueue(frameBytes, isStream)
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
					slog.Error("rpc event listener panicked", "event", ev.Name, "panic", r)
				}
			}()
			fn(ev)
		}()
	}
}
