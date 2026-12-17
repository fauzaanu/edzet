package transport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
	runSession(ctx, "ws"+strings.TrimPrefix(source.URL, "http"), [32]byte{1}, nil)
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
