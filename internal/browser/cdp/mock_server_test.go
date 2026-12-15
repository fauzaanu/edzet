package cdp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

type recordedCall struct {
	ID        int64
	SessionID string
	Method    string
	Params    json.RawMessage
}

type mockHandler func(ctx context.Context, call recordedCall) (any, *ProtocolError)

type mockCDPServer struct {
	mu       sync.Mutex
	handlers map[string]mockHandler
	calls    []recordedCall

	// Outbound transport writer (set per transport mode)
	sendMu sync.Mutex
	sendFn func(raw []byte) error
}

func newMockCDPServer() *mockCDPServer {
	return &mockCDPServer{
		handlers: make(map[string]mockHandler),
	}
}

func (m *mockCDPServer) Handle(method string, fn mockHandler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlers[method] = fn
}

func (m *mockCDPServer) Calls() []recordedCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]recordedCall, len(m.calls))
	copy(out, m.calls)
	return out
}

func (m *mockCDPServer) CallsByMethod(method string) []recordedCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []recordedCall
	for _, c := range m.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (m *mockCDPServer) ResetCalls() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = nil
}

func (m *mockCDPServer) EmitEvent(sessionID, method string, params any) error {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	msg := struct {
		Method    string          `json:"method"`
		SessionID string          `json:"sessionId,omitempty"`
		Params    json.RawMessage `json:"params,omitempty"`
	}{
		Method:    method,
		SessionID: sessionID,
		Params:    rawParams,
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return m.sendRaw(raw)
}

func (m *mockCDPServer) sendRaw(raw []byte) error {
	m.sendMu.Lock()
	fn := m.sendFn
	m.sendMu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(raw)
}

func (m *mockCDPServer) processFrame(ctx context.Context, raw []byte) {
	var req struct {
		ID        int64           `json:"id"`
		Method    string          `json:"method"`
		SessionID string          `json:"sessionId"`
		Params    json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return
	}

	call := recordedCall{
		ID:        req.ID,
		SessionID: req.SessionID,
		Method:    req.Method,
		Params:    append(json.RawMessage(nil), req.Params...),
	}

	m.mu.Lock()
	m.calls = append(m.calls, call)
	handler := m.handlers[req.Method]
	m.mu.Unlock()

	var result any
	var protoErr *ProtocolError
	if handler != nil {
		result, protoErr = handler(ctx, call)
	} else {
		result = map[string]any{}
	}

	resp := struct {
		ID        int64          `json:"id"`
		SessionID string         `json:"sessionId,omitempty"`
		Result    any            `json:"result,omitempty"`
		Error     *ProtocolError `json:"error,omitempty"`
	}{
		ID:        req.ID,
		SessionID: req.SessionID,
		Error:     protoErr,
	}
	if protoErr == nil {
		if result == nil {
			result = map[string]any{}
		}
		resp.Result = result
	}
	encoded, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_ = m.sendRaw(encoded)
}

// attachChannel starts serving the mock CDP server over an in-process ChannelTransport.
func (m *mockCDPServer) attachChannel(t *testing.T) *Client {
	t.Helper()
	tr := NewChannelTransport()
	peer := tr.Peer()

	ctx, cancel := context.WithCancel(context.Background())

	m.sendMu.Lock()
	m.sendFn = func(raw []byte) error {
		return peer.Send(ctx, raw)
	}
	m.sendMu.Unlock()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			raw, err := peer.Receive(ctx)
			if err != nil {
				return
			}
			// Handle each request in its own goroutine so concurrency & blocking tests work.
			wg.Add(1)
			go func(frame []byte) {
				defer wg.Done()
				m.processFrame(ctx, frame)
			}(raw)
		}
	}()

	client := NewClient(tr)
	t.Cleanup(func() {
		cancel()
		_ = client.Close()
		_ = peer.Close()
		wg.Wait()
	})
	return client
}

// attachWebSocket starts an httptest loopback WebSocket server speaking CDP and returns a dialed Client.
func (m *mockCDPServer) attachWebSocket(t *testing.T) (*Client, string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())

	var srvWG sync.WaitGroup
	var connMu sync.Mutex
	var activeConn *websocket.Conn

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(MaxFrameBytes)

		connMu.Lock()
		activeConn = conn
		connMu.Unlock()

		var wsWriteMu sync.Mutex
		m.sendMu.Lock()
		m.sendFn = func(raw []byte) error {
			wsWriteMu.Lock()
			defer wsWriteMu.Unlock()
			return conn.Write(ctx, websocket.MessageText, raw)
		}
		m.sendMu.Unlock()

		defer func() {
			_ = conn.Close(websocket.StatusNormalClosure, "bye")
		}()

		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			srvWG.Add(1)
			go func(frame []byte) {
				defer srvWG.Done()
				m.processFrame(ctx, frame)
			}(append([]byte(nil), data...))
		}
	}))

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	tr, err := DialWebSocket(context.Background(), wsURL)
	if err != nil {
		cancel()
		ts.Close()
		t.Fatalf("DialWebSocket(%q): %v", wsURL, err)
	}
	client := NewClient(tr)

	t.Cleanup(func() {
		cancel()
		_ = client.Close()
		connMu.Lock()
		if activeConn != nil {
			_ = activeConn.Close(websocket.StatusNormalClosure, "shutdown")
		}
		connMu.Unlock()
		srvWG.Wait()
		ts.Close()
	})
	return client, wsURL
}
