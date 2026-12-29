package rpc

import (
	"context"
	"encoding/json"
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

	eventAuthTimeout     = 5 * time.Second
	eventWriteTimeout    = 5 * time.Second
	eventClientQueueSize = 256
	maxEventMessageBytes = 16 << 20
)

// TokenVerifier validates a presented core capability token in constant time.
// *desktop.CoreGate implements this interface via VerifyToken.
type TokenVerifier interface {
	VerifyToken(presented string) bool
}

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

type eventClient struct {
	id         uint64
	windowName string
	conn       *websocket.Conn
	send       chan []byte
	done       chan struct{}
	closeOnce  sync.Once
}

func (c *eventClient) closeDone() {
	c.closeOnce.Do(func() {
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

	mu        sync.RWMutex
	closed    bool
	clients   map[uint64]*eventClient
	listeners map[string][]eventListener
}

// NewEventHub creates an EventHub authenticated against verifier.
func NewEventHub(verifier TokenVerifier) *EventHub {
	return &EventHub{
		verifier:  verifier,
		clients:   make(map[uint64]*eventClient),
		listeners: make(map[string][]eventListener),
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

	frameBytes, err := json.Marshal(eventOutboundFrame{
		Type: "event",
		Name: name,
		Data: payload,
	})
	if err == nil {
		h.broadcast(frameBytes)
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

	client := &eventClient{
		id:         h.nextID.Add(1),
		windowName: auth.WindowName,
		conn:       conn,
		send:       make(chan []byte, eventClientQueueSize),
		done:       make(chan struct{}),
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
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
			select {
			case <-client.done:
				return
			case msg := <-client.send:
				wCtx, cancel := context.WithTimeout(r.Context(), eventWriteTimeout)
				writeErr := conn.Write(wCtx, websocket.MessageText, msg)
				cancel()
				if writeErr != nil {
					_ = conn.Close(websocket.StatusGoingAway, "write failed")
					return
				}
			}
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
			h.dispatchListeners(Event{
				Name:   frame.Name,
				Data:   frame.Data,
				Sender: client.windowName,
			})
		}
	}

	client.closeDone()
	<-writerDone
}

func (h *EventHub) broadcast(frameBytes []byte) {
	h.mu.RLock()
	clients := make([]*eventClient, 0, len(h.clients))
	for _, c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()

	for _, c := range clients {
		select {
		case <-c.done:
		case c.send <- frameBytes:
		default:
			// Slow client: drop frame rather than blocking Go callers.
		}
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
		fn(ev)
	}
}
