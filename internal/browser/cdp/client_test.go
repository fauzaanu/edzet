package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestValidateLoopbackWSURL(t *testing.T) {
	valid := []string{
		"ws://127.0.0.1:9222/devtools/page/1",
		"wss://127.0.0.1:9222/devtools/browser/abc",
		"ws://[::1]:9222/devtools/page/1",
		"ws://localhost:9222/devtools/page/1",
		"WS://LOCALHOST:9222/devtools/page/1",
	}
	for _, u := range valid {
		if _, err := ValidateLoopbackWSURL(u); err != nil {
			t.Errorf("expected valid loopback url %q, got error: %v", u, err)
		}
	}

	nonLoopback := []string{
		"ws://example.com:9222/devtools/page/1",
		"ws://192.168.1.10:9222/devtools/page/1",
		"ws://0.0.0.0:9222/devtools/page/1",
		"ws://127.0.0.2:9222/devtools/page/1",
		"ws://[::2]:9222/devtools/page/1",
		"ws://10.0.0.1:9222/devtools/page/1",
		"ws://localhost.evil.com:9222/devtools/page/1",
	}
	for _, u := range nonLoopback {
		_, err := DialWebSocket(context.Background(), u)
		if !errors.Is(err, ErrNonLoopbackURL) {
			t.Errorf("expected ErrNonLoopbackURL for %q, got: %v", u, err)
		}
	}

	malformed := []string{
		"",
		"http://127.0.0.1:9222/devtools/page/1",
		"https://localhost:9222/devtools/page/1",
		"ws://user:pass@127.0.0.1:9222/devtools/page/1",
		"ws:///no-host",
	}
	for _, u := range malformed {
		_, err := DialWebSocket(context.Background(), u)
		if !errors.Is(err, ErrInvalidWSURL) {
			t.Errorf("expected ErrInvalidWSURL for %q, got: %v", u, err)
		}
	}
}

func TestCallbackChannelTransport(t *testing.T) {
	var sent [][]byte
	var tr *ChannelTransport
	tr = NewCallbackChannelTransport(func(ctx context.Context, raw []byte) error {
		sent = append(sent, raw)
		var req struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return err
		}
		resp, _ := json.Marshal(map[string]any{
			"id":     req.ID,
			"result": map[string]any{"ok": true},
		})
		return tr.Deliver(ctx, resp)
	})

	client := NewClient(tr)
	defer client.Close()

	var out struct {
		OK bool `json:"ok"`
	}
	if err := client.Call(context.Background(), "", "Browser.getVersion", nil, &out); err != nil {
		t.Fatalf("Call over CallbackChannelTransport failed: %v", err)
	}
	if !out.OK || len(sent) != 1 {
		t.Fatalf("unexpected result: ok=%v sent=%d", out.OK, len(sent))
	}
}

func TestClientConcurrentCallsAndCorrelation(t *testing.T) {
	modes := []struct {
		name  string
		setup func(t *testing.T, srv *mockCDPServer) *Client
	}{
		{
			name:  "channel",
			setup: func(t *testing.T, srv *mockCDPServer) *Client { return srv.attachChannel(t) },
		},
		{
			name: "websocket",
			setup: func(t *testing.T, srv *mockCDPServer) *Client {
				c, _ := srv.attachWebSocket(t)
				return c
			},
		},
	}

	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			srv := newMockCDPServer()
			srv.Handle("Test.echo", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
				var p struct {
					Seq   int `json:"seq"`
					Delay int `json:"delayMs"`
				}
				_ = json.Unmarshal(call.Params, &p)
				if p.Delay > 0 {
					time.Sleep(time.Duration(p.Delay) * time.Millisecond)
				}
				return map[string]any{
					"seq":       p.Seq,
					"sessionId": call.SessionID,
				}, nil
			})
			srv.Handle("Test.fail", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
				return nil, &ProtocolError{Code: -32000, Message: "boom", Data: "details"}
			})

			client := mode.setup(t, srv)

			const n = 24
			var wg sync.WaitGroup
			errCh := make(chan error, n)
			for i := 0; i < n; i++ {
				wg.Add(1)
				go func(seq int) {
					defer wg.Done()
					var out struct {
						Seq       int    `json:"seq"`
						SessionID string `json:"sessionId"`
					}
					sid := fmt.Sprintf("sess-%d", seq%3)
					err := client.Call(context.Background(), sid, "Test.echo", map[string]any{
						"seq":     seq,
						"delayMs": (n - seq) % 7,
					}, &out)
					if err != nil {
						errCh <- err
						return
					}
					if out.Seq != seq || out.SessionID != sid {
						errCh <- fmt.Errorf("mismatched response: got (%d,%q) want (%d,%q)", out.Seq, out.SessionID, seq, sid)
					}
				}(i)
			}
			wg.Wait()
			close(errCh)
			for err := range errCh {
				t.Fatalf("concurrent call failed: %v", err)
			}

			// Protocol error propagation
			err := client.Call(context.Background(), "", "Test.fail", nil, nil)
			var protoErr *ProtocolError
			if !errors.As(err, &protoErr) || protoErr.Code != -32000 {
				t.Fatalf("expected ProtocolError -32000, got: %v", err)
			}
		})
	}
}

func TestClientTimeoutAndShutdownCancelsInFlight(t *testing.T) {
	srv := newMockCDPServer()
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })

	srv.Handle("Test.hang", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return nil, nil
		case <-release:
			return map[string]any{}, nil
		}
	})

	client := srv.attachChannel(t)

	// 1. Context timeout cancels single call without killing client.
	shortCtx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := client.Call(shortCtx, "", "Test.hang", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got: %v", err)
	}

	// 2. Shutdown cancels multiple in-flight calls immediately.
	const inflight = 3
	results := make(chan error, inflight)
	for i := 0; i < inflight; i++ {
		go func() {
			results <- client.Call(context.Background(), "", "Test.hang", nil, nil)
		}()
	}
	for i := 0; i < inflight; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for in-flight calls to reach mock server")
		}
	}

	if err := client.Close(); err != nil {
		t.Fatalf("client.Close() error: %v", err)
	}

	for i := 0; i < inflight; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, ErrClientClosed) {
				t.Fatalf("expected ErrClientClosed after Close, got: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("in-flight call did not unblock after Close")
		}
	}

	// 3. Subsequent calls after Close fail immediately.
	if err := client.Call(context.Background(), "", "Test.hang", nil, nil); !errors.Is(err, ErrClientClosed) {
		t.Fatalf("expected ErrClientClosed on post-close Call, got: %v", err)
	}
}

func TestClientEventHandlerCanCallWithoutDeadlock(t *testing.T) {
	srv := newMockCDPServer()
	srv.Handle("Test.ping", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{"pong": true}, nil
	})
	client := srv.attachChannel(t)

	done := make(chan bool, 1)
	unsub := client.OnEvent("Custom.event", func(sessionID string, params json.RawMessage) {
		var out struct {
			Pong bool `json:"pong"`
		}
		if err := client.Call(context.Background(), sessionID, "Test.ping", nil, &out); err != nil {
			done <- false
			return
		}
		done <- out.Pong
	})
	defer unsub()

	if err := srv.EmitEvent("s1", "Custom.event", map[string]any{"hello": "world"}); err != nil {
		t.Fatalf("EmitEvent: %v", err)
	}

	select {
	case ok := <-done:
		if !ok {
			t.Fatal("nested Call inside OnEvent failed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deadlock: nested Call inside OnEvent timed out")
	}
}

func TestClientEventQueueBoundedAndResetsBackingArray(t *testing.T) {
	tr := NewChannelTransport()
	client := NewClient(tr)
	defer client.Close()

	// Block the event dispatcher so events accumulate in eventQueue.
	blocker := make(chan struct{})
	firstEntered := make(chan struct{})
	var mu sync.Mutex
	var received []int
	var firstOnce sync.Once
	client.OnEvent("Flood.event", func(_ string, params json.RawMessage) {
		firstOnce.Do(func() {
			close(firstEntered)
			<-blocker
		})
		var payload struct {
			Seq int `json:"seq"`
		}
		if err := json.Unmarshal(params, &payload); err == nil {
			mu.Lock()
			received = append(received, payload.Seq)
			mu.Unlock()
		}
	})

	// Trigger the first event to park eventLoop inside the handler.
	client.enqueueEvent(queuedEvent{method: "Flood.event", params: json.RawMessage(`{"seq":0}`)})
	select {
	case <-firstEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for eventLoop to enter handler")
	}

	// Flood more than maxQueuedEvents events while eventLoop is blocked.
	const totalExtra = maxQueuedEvents + 250
	for i := 1; i <= totalExtra; i++ {
		client.enqueueEvent(queuedEvent{
			method: "Flood.event",
			params: json.RawMessage(fmt.Sprintf(`{"seq":%d}`, i)),
		})
	}

	client.eventQueueMu.Lock()
	queuedLen := client.eventCount
	client.eventQueueMu.Unlock()
	if queuedLen != maxQueuedEvents {
		t.Fatalf("expected eventQueue capped at %d, got %d", maxQueuedEvents, queuedLen)
	}

	// Unblock and wait for all queued events to drain.
	close(blocker)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n == 1+maxQueuedEvents {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	gotCount := len(received)
	lastSeq := -1
	secondSeq := -1
	if gotCount > 1 {
		secondSeq = received[1]
		lastSeq = received[gotCount-1]
	}
	mu.Unlock()

	if gotCount != 1+maxQueuedEvents {
		t.Fatalf("expected %d delivered events (1 + cap), got %d", 1+maxQueuedEvents, gotCount)
	}
	// Oldest 250 overflow events (1..250) should have been dropped; newest (totalExtra) retained.
	if secondSeq != 251 || lastSeq != totalExtra {
		t.Fatalf("expected oldest dropped (first queued seq=251, last=%d), got second=%d last=%d", totalExtra, secondSeq, lastSeq)
	}

	// Verify empty queue released large backing array.
	client.eventQueueMu.Lock()
	afterLen := client.eventCount
	afterCap := cap(client.eventQueue)
	client.eventQueueMu.Unlock()
	if afterLen != 0 || afterCap > 256 {
		t.Fatalf("expected empty eventQueue with released backing array, got len=%d cap=%d", afterLen, afterCap)
	}
}

func TestClientReadLoopDropsUnregisteredEvents(t *testing.T) {
	tr := NewChannelTransport()
	client := NewClient(tr)
	defer client.Close()

	// Park eventLoop inside a registered event handler so anything queued would remain visible.
	blocker := make(chan struct{})
	firstEntered := make(chan struct{})
	var firstOnce sync.Once
	client.OnEvent("Registered.event", func(_ string, _ json.RawMessage) {
		firstOnce.Do(func() {
			close(firstEntered)
			<-blocker
		})
	})

	evtRaw, _ := json.Marshal(map[string]any{"method": "Registered.event", "params": map[string]any{}})
	if err := tr.Peer().Send(context.Background(), evtRaw); err != nil {
		t.Fatalf("send registered event: %v", err)
	}
	select {
	case <-firstEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for registered event")
	}

	// Send 50 unregistered noisy events followed by an RPC response to synchronize readLoop.
	noiseRaw, _ := json.Marshal(map[string]any{"method": "Network.dataReceived", "params": map[string]any{"dataLength": 4096}})
	for i := 0; i < 50; i++ {
		if err := tr.Peer().Send(context.Background(), noiseRaw); err != nil {
			t.Fatalf("send noise event: %v", err)
		}
	}
	// Send a sentinel registered event to confirm readLoop processed all noise frames.
	if err := tr.Peer().Send(context.Background(), evtRaw); err != nil {
		t.Fatalf("send sentinel event: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		client.eventQueueMu.Lock()
		n := client.eventCount
		client.eventQueueMu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	client.eventQueueMu.Lock()
	queued := client.eventCount
	client.eventQueueMu.Unlock()
	close(blocker)

	if queued != 1 {
		t.Fatalf("expected only 1 sentinel registered event queued (unregistered dropped), got %d", queued)
	}
}
