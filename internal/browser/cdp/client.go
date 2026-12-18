package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
)

// ErrClientClosed is returned when a CDP call is attempted on or cancelled by a closed Client.
var ErrClientClosed = errors.New("cdp: client closed")

// ProtocolError represents a JSON-RPC error returned by the CDP target.
type ProtocolError struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data,omitempty"`
}

func (e *ProtocolError) Error() string {
	if e == nil {
		return ""
	}
	if e.Data != "" {
		return fmt.Sprintf("cdp protocol error %d: %s (%s)", e.Code, e.Message, e.Data)
	}
	return fmt.Sprintf("cdp protocol error %d: %s", e.Code, e.Message)
}

type rpcRequest struct {
	ID        int64  `json:"id"`
	Method    string `json:"method"`
	Params    any    `json:"params,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
}

type rpcEnvelope struct {
	ID        *int64          `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *ProtocolError  `json:"error,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
}

type rpcResponse struct {
	result json.RawMessage
	err    error
}

type eventHandler struct {
	id uint64
	fn func(sessionID string, params json.RawMessage)
}

type eventHandlerIndex struct {
	hasWildcard bool
	methods     map[string]struct{}
}

type queuedEvent struct {
	method    string
	sessionID string
	params    json.RawMessage
}

// Client is a concurrent JSON-RPC Chrome DevTools Protocol client over a Transport.
type Client struct {
	transport Transport

	nextID atomic.Int64

	ctx    context.Context
	cancel context.CancelFunc

	pendingMu sync.Mutex
	pending   map[int64]chan rpcResponse

	eventsMu      sync.RWMutex
	nextHandlerID uint64
	handlers      map[string][]eventHandler
	handlerIndex  atomic.Pointer[eventHandlerIndex]

	eventQueueMu   sync.Mutex
	eventQueueCond *sync.Cond
	eventQueue     []queuedEvent
	eventHead      int
	eventCount     int
	eventClosed    bool

	closeOnce sync.Once
	done      chan struct{}

	errMu    sync.RWMutex
	closeErr error

	wg sync.WaitGroup
}

// NewClient constructs a Client bound to transport and begins reading CDP messages immediately.
func NewClient(transport Transport) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		transport: transport,
		ctx:       ctx,
		cancel:    cancel,
		pending:   make(map[int64]chan rpcResponse),
		handlers:  make(map[string][]eventHandler),
		done:      make(chan struct{}),
	}
	c.eventQueueCond = sync.NewCond(&c.eventQueueMu)

	c.wg.Add(2)
	go c.eventLoop()
	go c.readLoop()

	return c
}

// Call invokes a CDP method on the optional sessionID, waiting for the correlated response
// or context cancellation. If out is non-nil, the JSON result is unmarshaled into out.
func (c *Client) Call(ctx context.Context, sessionID, method string, params any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-c.done:
		return c.shutdownError()
	default:
	}

	id := c.nextID.Add(1)
	req := rpcRequest{
		ID:        id,
		Method:    method,
		Params:    params,
		SessionID: sessionID,
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("cdp: marshal %s request: %w", method, err)
	}

	respCh := make(chan rpcResponse, 1)

	c.pendingMu.Lock()
	select {
	case <-c.done:
		c.pendingMu.Unlock()
		return c.shutdownError()
	default:
		c.pending[id] = respCh
	}
	c.pendingMu.Unlock()

	if err := c.transport.Send(ctx, raw); err != nil {
		c.removePending(id)
		select {
		case <-c.done:
			return c.shutdownError()
		default:
		}
		return fmt.Errorf("cdp: send %s: %w", method, err)
	}

	select {
	case resp := <-respCh:
		if resp.err != nil {
			return resp.err
		}
		if out != nil && len(resp.result) > 0 && string(resp.result) != "null" {
			if err := json.Unmarshal(resp.result, out); err != nil {
				return fmt.Errorf("cdp: decode %s response: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.removePending(id)
		return ctx.Err()
	case <-c.done:
		c.removePending(id)
		return c.shutdownError()
	}
}

// OnEvent registers fn to be invoked whenever a CDP event with the given method arrives.
// Handlers are invoked in arrival order on an event-dispatch goroutine decoupled from the
// transport read loop, so handlers may safely call Client.Call without deadlocking.
// The returned function removes the subscription and is safe to call multiple times.
func (c *Client) OnEvent(method string, fn func(sessionID string, params json.RawMessage)) func() {
	if fn == nil || method == "" {
		return func() {}
	}

	c.eventsMu.Lock()
	c.nextHandlerID++
	id := c.nextHandlerID
	c.handlers[method] = append(c.handlers[method], eventHandler{id: id, fn: fn})
	c.rebuildHandlerIndexLocked()
	c.eventsMu.Unlock()

	var unsubOnce sync.Once
	return func() {
		unsubOnce.Do(func() {
			c.eventsMu.Lock()
			defer c.eventsMu.Unlock()
			list := c.handlers[method]
			for i, h := range list {
				if h.id == id {
					list = append(list[:i], list[i+1:]...)
					break
				}
			}
			if len(list) == 0 {
				delete(c.handlers, method)
			} else {
				c.handlers[method] = list
			}
			c.rebuildHandlerIndexLocked()
		})
	}
}

func (c *Client) rebuildHandlerIndexLocked() {
	if len(c.handlers) == 0 {
		c.handlerIndex.Store(nil)
		return
	}
	idx := &eventHandlerIndex{
		methods: make(map[string]struct{}, len(c.handlers)),
	}
	for m, list := range c.handlers {
		if len(list) == 0 {
			continue
		}
		if m == "*" {
			idx.hasWildcard = true
		} else {
			idx.methods[m] = struct{}{}
		}
	}
	c.handlerIndex.Store(idx)
}

func (c *Client) hasEventHandler(method string) bool {
	idx := c.handlerIndex.Load()
	if idx == nil {
		return false
	}
	if idx.hasWildcard {
		return true
	}
	_, ok := idx.methods[method]
	return ok
}

// Done is closed when the Client has shut down.
func (c *Client) Done() <-chan struct{} {
	return c.done
}

// Err returns the error that caused the Client to shut down, or ErrClientClosed if closed cleanly.
func (c *Client) Err() error {
	c.errMu.RLock()
	defer c.errMu.RUnlock()
	return c.closeErr
}

// Close shuts down the Client, closes its underlying Transport, and cancels all in-flight calls.
func (c *Client) Close() error {
	var err error
	c.shutdown(ErrClientClosed, func() {
		err = c.transport.Close()
	})
	c.wg.Wait()
	return err
}

func (c *Client) shutdown(reason error, closeTransport func()) {
	c.closeOnce.Do(func() {
		c.errMu.Lock()
		if reason == nil {
			reason = ErrClientClosed
		}
		c.closeErr = reason
		c.errMu.Unlock()

		c.cancel()
		close(c.done)

		if closeTransport != nil {
			closeTransport()
		}

		// Fail all in-flight RPC calls immediately.
		c.pendingMu.Lock()
		for id, ch := range c.pending {
			select {
			case ch <- rpcResponse{err: reason}:
			default:
			}
			delete(c.pending, id)
		}
		c.pendingMu.Unlock()

		// Wake and stop the event dispatcher loop.
		c.eventQueueMu.Lock()
		c.eventClosed = true
		c.eventQueueCond.Broadcast()
		c.eventQueueMu.Unlock()
	})
}

func (c *Client) shutdownError() error {
	c.errMu.RLock()
	err := c.closeErr
	c.errMu.RUnlock()
	if err != nil {
		return err
	}
	return ErrClientClosed
}

func (c *Client) removePending(id int64) {
	c.pendingMu.Lock()
	delete(c.pending, id)
	c.pendingMu.Unlock()
}

func (c *Client) readLoop() {
	defer c.wg.Done()
	for {
		raw, err := c.transport.Receive(c.ctx)
		if err != nil {
			c.shutdown(fmt.Errorf("%w: %v", ErrClientClosed, err), func() {
				_ = c.transport.Close()
			})
			return
		}
		if len(raw) == 0 {
			continue
		}

		var env rpcEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			// Ignore malformed frames rather than crashing the connection.
			continue
		}

		if env.ID != nil {
			c.dispatchResponse(*env.ID, env.Result, env.Error)
			continue
		}

		if env.Method != "" {
			if !c.hasEventHandler(env.Method) {
				continue
			}
			c.enqueueEvent(queuedEvent{
				method:    env.Method,
				sessionID: env.SessionID,
				params:    append(json.RawMessage(nil), env.Params...),
			})
		}
	}
}

func (c *Client) dispatchResponse(id int64, result json.RawMessage, protoErr *ProtocolError) {
	c.pendingMu.Lock()
	ch, ok := c.pending[id]
	if ok {
		delete(c.pending, id)
	}
	c.pendingMu.Unlock()

	if !ok {
		return
	}

	resp := rpcResponse{result: result}
	if protoErr != nil {
		resp.err = protoErr
	}
	select {
	case ch <- resp:
	default:
	}
}

const maxQueuedEvents = 4096

func (c *Client) enqueueEvent(evt queuedEvent) {
	c.eventQueueMu.Lock()
	if !c.eventClosed {
		if c.eventCount >= maxQueuedEvents {
			// O(1) ring-buffer overwrite of the oldest event to cap memory growth on noisy pages.
			c.eventQueue[c.eventHead] = evt
			c.eventHead = (c.eventHead + 1) % len(c.eventQueue)
		} else {
			if c.eventCount == len(c.eventQueue) {
				newCap := len(c.eventQueue) * 2
				if newCap == 0 {
					newCap = 16
				}
				if newCap > maxQueuedEvents {
					newCap = maxQueuedEvents
				}
				grown := make([]queuedEvent, newCap)
				if c.eventCount > 0 {
					n := copy(grown, c.eventQueue[c.eventHead:])
					copy(grown[n:], c.eventQueue[:c.eventHead])
				}
				c.eventQueue = grown
				c.eventHead = 0
			}
			tail := (c.eventHead + c.eventCount) % len(c.eventQueue)
			c.eventQueue[tail] = evt
			c.eventCount++
		}
		c.eventQueueCond.Signal()
	}
	c.eventQueueMu.Unlock()
}

func (c *Client) eventLoop() {
	defer c.wg.Done()
	for {
		c.eventQueueMu.Lock()
		for c.eventCount == 0 && !c.eventClosed {
			c.eventQueueCond.Wait()
		}
		if c.eventClosed {
			c.eventQueue = nil
			c.eventHead = 0
			c.eventCount = 0
			c.eventQueueMu.Unlock()
			return
		}
		evt := c.eventQueue[c.eventHead]
		c.eventQueue[c.eventHead] = queuedEvent{}
		c.eventHead = (c.eventHead + 1) % len(c.eventQueue)
		c.eventCount--
		if c.eventCount == 0 {
			c.eventHead = 0
			if cap(c.eventQueue) > 256 {
				c.eventQueue = nil
			}
		}
		c.eventQueueMu.Unlock()

		c.deliverEvent(evt)
	}
}

func (c *Client) deliverEvent(evt queuedEvent) {
	c.eventsMu.RLock()
	exact := c.handlers[evt.method]
	wildcard := c.handlers["*"]
	total := len(exact) + len(wildcard)
	if total == 0 {
		c.eventsMu.RUnlock()
		return
	}
	callbacks := make([]func(string, json.RawMessage), 0, total)
	for _, h := range exact {
		callbacks = append(callbacks, h.fn)
	}
	for _, h := range wildcard {
		callbacks = append(callbacks, h.fn)
	}
	c.eventsMu.RUnlock()

	for _, fn := range callbacks {
		fn(evt.sessionID, evt.params)
	}
}
