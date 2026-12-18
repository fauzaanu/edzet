package transport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestRelayURL(t *testing.T) {
	for _, s := range []string{"wss://relay.edzet.com", "wss://example.org:8443/", "ws://127.0.0.1:8787", "ws://[::1]", "ws://localhost"} {
		if !ValidRelayURL(s) {
			t.Errorf("expected valid origin %q", s)
		}
	}
	for _, s := range []string{"", "https://example.org", "ws://example.org", "ws://127.0.0.1.example.org", "ws://localhost@elsewhere", "wss://user@example.org", "wss://example.org/a", "wss://example.org?", "wss://example.org#x", "wss://example.org:99999", "wss://example.org:", "ws://localhost:0"} {
		if ValidRelayURL(s) {
			t.Errorf("unexpected valid origin %q", s)
		}
	}
}

func TestInvalidConfig(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	handler := func(context.Context, []byte) []byte { return nil }
	if err := Run(ctx, "ws://localhost", [32]byte{}, handler); err == nil || err == context.Canceled {
		t.Fatal("accepted zero key")
	}
}

func TestNoRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected redirect")
	}))
	defer target.Close()
	source := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer source.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, _ = runSession(ctx, "ws"+strings.TrimPrefix(source.URL, "http"), [32]byte{1}, nil, nil)
}

func TestRelayRejectsMalformedRoomAndBrowserOrigins(t *testing.T) {
	for _, test := range []struct{ room, origin string }{
		{"bad", ""},
		{strings.Repeat("0", 64), "https://example.org"},
	} {
		req := httptest.NewRequest("GET", "/v1/phone", nil)
		req.Header.Set(roomHeader, test.room)
		req.Header.Set("Origin", test.origin)
		resp := httptest.NewRecorder()
		Relay().ServeHTTP(resp, req)
		if resp.Code != http.StatusBadRequest {
			t.Fatalf("status %d", resp.Code)
		}
	}
}

// A grant can disappear between configuration validation and dialing.
func TestMissingGrantBeforeRelayDial(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("dialed relay after grant disappeared")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	first := true
	err := RunPaired(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), func() [32]byte {
		if first {
			first = false
			return [32]byte{1}
		}
		return [32]byte{}
	}, func(context.Context, []byte) []byte { return nil })
	if err == nil || ctx.Err() != nil {
		t.Fatal("did not stop immediately on missing grant")
	}
}

func TestRunPairedWithHooksBackoffAndCallbacks(t *testing.T) {
	origBase, origMax, origHealthy := relayBackoffBase, relayBackoffMax, relayHealthyThreshold
	relayBackoffBase = 25 * time.Millisecond
	relayBackoffMax = 100 * time.Millisecond
	relayHealthyThreshold = 80 * time.Millisecond
	t.Cleanup(func() {
		relayBackoffBase = origBase
		relayBackoffMax = origMax
		relayHealthyThreshold = origHealthy
	})

	// Server rejects first 3 dials, then accepts a WS connection and holds it healthy briefly.
	var attempts atomic.Int32
	var dialErrors atomic.Int32
	var connectedCalls atomic.Int32
	var dialTimesMu sync.Mutex
	var dialTimes []time.Time

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dialTimesMu.Lock()
		dialTimes = append(dialTimes, time.Now())
		dialTimesMu.Unlock()
		n := attempts.Add(1)
		if n <= 3 {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		time.Sleep(120 * time.Millisecond)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- RunPairedWithHooks(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), func() [32]byte { return [32]byte{7} }, func(_ context.Context, b []byte) []byte { return b }, PairedHooks{
			OnDialError: func(error) { dialErrors.Add(1) },
			OnConnected: func() {
				if connectedCalls.Add(1) >= 2 {
					cancel()
				}
			},
		})
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("RunPairedWithHooks did not finish")
	}

	if dialErrors.Load() < 3 {
		t.Fatalf("expected >= 3 OnDialError callbacks, got %d", dialErrors.Load())
	}
	if connectedCalls.Load() < 2 {
		t.Fatalf("expected >= 2 OnConnected callbacks (rejoin after healthy session), got %d", connectedCalls.Load())
	}
	dialTimesMu.Lock()
	defer dialTimesMu.Unlock()
	if len(dialTimes) < 4 {
		t.Fatalf("expected >= 4 dial attempts, got %d", len(dialTimes))
	}
	// Second backoff gap (between attempt 2 and 3) should exceed first gap (or at least show non-zero delay).
	gap1 := dialTimes[1].Sub(dialTimes[0])
	gap2 := dialTimes[2].Sub(dialTimes[1])
	if gap1 < 15*time.Millisecond || gap2 < 30*time.Millisecond {
		t.Fatalf("expected exponential backoff delays, got gap1=%v gap2=%v", gap1, gap2)
	}
}

func TestRelayUnmatchedPerIPLimitAndIdleTimeout(t *testing.T) {
	origPerIP, origTimeout := relayMaxUnmatchedPerIP, relayUnmatchedTimeout
	relayMaxUnmatchedPerIP = 2
	relayUnmatchedTimeout = 200 * time.Millisecond
	t.Cleanup(func() {
		relayMaxUnmatchedPerIP = origPerIP
		relayUnmatchedTimeout = origTimeout
	})

	srv := httptest.NewServer(Relay())
	defer srv.Close()
	endpoint := "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/desktop"

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	dialDesk := func(seed byte) *websocket.Conn {
		t.Helper()
		room := strings.Repeat(string([]byte{'0' + (seed % 9), 'a'}), 32)
		c, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{
			HTTPHeader: http.Header{roomHeader: {room}},
		})
		if err != nil {
			t.Fatalf("dial %d: %v", seed, err)
		}
		return c
	}

	c1 := dialDesk(1)
	defer c1.CloseNow()
	c2 := dialDesk(2)
	defer c2.CloseNow()
	// Third unmatched room from the same IP must be rejected immediately with 429 before WebSocket upgrade.
	room3 := strings.Repeat("3a", 32)
	c3, resp, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{
		HTTPHeader: http.Header{roomHeader: {room3}},
	})
	if c3 != nil {
		c3.CloseNow()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		var code int
		if resp != nil {
			code = resp.StatusCode
		}
		t.Fatalf("expected 3rd unmatched room from same IP to fail with 429, err=%v status=%d", err, code)
	}

	// Unmatched desktop room c1 must also time out cleanly after relayUnmatchedTimeout (200ms).
	timeoutCtx, stopTimeout := context.WithTimeout(ctx, 1*time.Second)
	_, _, err = c1.Read(timeoutCtx)
	timedOut := timeoutCtx.Err() != nil
	stopTimeout()
	if err == nil || timedOut {
		t.Fatalf("expected unmatched room to expire after idle timeout, err=%v timedOut=%v", err, timedOut)
	}
}
