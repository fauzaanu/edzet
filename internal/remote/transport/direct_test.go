package transport_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"edzet/internal/remote/transport"
	"edzet/internal/remote/transport/transporttest"

	"github.com/coder/websocket"
)

func TestDirectPhone(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var key, wrong [32]byte
	rand.Read(key[:])
	rand.Read(wrong[:])
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = transport.ServeDirect(ctx, l, func() [32]byte { return key }, func(_ context.Context, b []byte) []byte { return b })
	}()
	url := "ws://" + l.Addr().String()
	if p, err := transporttest.Dial(ctx, url, wrong); err == nil {
		p.Close()
		t.Fatal("incorrect room accepted")
	}
	p, err := transporttest.Dial(ctx, url, key)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	// Unauthenticated caller must be rejected without disturbing active peer.
	if bad, err := transporttest.Dial(ctx, url, wrong); err == nil {
		bad.Close()
		t.Fatal("incorrect room accepted while active")
	}
	data := strings.Repeat("ދ", 512)
	if reply, err := p.Request(ctx, []byte(data)); err != nil || string(reply) != data {
		t.Fatal("direct encrypted request failed after rejected wrong-room dial")
	}
	// Authenticated reconnect cleanly preempts the stale peer.
	other, err := transporttest.Dial(ctx, url, key)
	if err != nil {
		t.Fatalf("authenticated takeover failed: %v", err)
	}
	defer other.Close()
	if reply, err := other.Request(ctx, []byte(data)); err != nil || string(reply) != data {
		t.Fatalf("takeover peer request failed: %v", err)
	}
	if _, err := p.Request(ctx, []byte("stale")); err == nil {
		t.Fatal("preempted peer unexpectedly succeeded")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("listener did not stop")
	}
}

func TestDirectPushSerialization(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var key [32]byte
	rand.Read(key[:])

	peerCh := make(chan context.Context, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = transport.ServeDirect(ctx, l, func() [32]byte { return key }, func(peer context.Context, b []byte) []byte {
			select {
			case peerCh <- transport.PeerContext(peer):
			default:
			}
			return b
		})
	}()
	defer func() { cancel(); <-done }()

	p, err := transporttest.Dial(ctx, "ws://"+l.Addr().String(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	if reply, err := p.Request(ctx, []byte(`{"op":"ping","rid":1}`)); err != nil || string(reply) != `{"op":"ping","rid":1}` {
		t.Fatalf("initial request failed: %v %q", err, reply)
	}
	peerCtx := <-peerCh
	if !transport.Push(peerCtx, []byte(`{"rid":0,"push":"sidebar","seq":1,"ts":1,"data":{}}`)) {
		t.Fatal("expected transport.Push to succeed")
	}
	// Next read from phone should see the pushed frame.
	got, err := p.Read(ctx)
	if err != nil {
		t.Fatalf("read push frame: %v", err)
	}
	if !strings.Contains(string(got), `"push":"sidebar"`) {
		t.Fatalf("unexpected push frame: %q", got)
	}
}

func TestDirectAcceptsLargeCloudflareHeadersAndRejectsRoot(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var key [32]byte
	rand.Read(key[:])
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = transport.ServeDirect(ctx, l, func() [32]byte { return key }, func(_ context.Context, b []byte) []byte { return b })
	}()
	defer func() { cancel(); <-done }()

	// Root path must NOT be mounted (404).
	resp, err := http.Get("http://" + l.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET / returned %d, want 404", resp.StatusCode)
	}

	// Send > 8 KiB (and < 16 KiB) of Cloudflare edge headers to /v1/phone;
	// verify the HTTP server does NOT reject with 431 Request Header Fields Too Large.
	bigHeaders := http.Header{
		"X-Edzet-Room":    {hex.EncodeToString(make([]byte, 32))}, // wrong room -> 404, not 431
		"CF-Connecting-IP": {"203.0.113.42"},
		"CF-Ray":           {"8f1234567890abcd-MLE"},
		"CF-Visitor":       {`{"scheme":"https"}`},
		"CDN-Loop":         {"cloudflare; loops=1"},
		"X-Forwarded-For":  {strings.Repeat("203.0.113.1, ", 750)}, // ~9.7 KiB
	}
	_, wsResp, err := websocket.Dial(ctx, "ws://"+l.Addr().String()+"/v1/phone", &websocket.DialOptions{
		HTTPHeader: bigHeaders,
	})
	if err == nil {
		t.Fatal("wrong room unexpectedly connected")
	}
	if wsResp == nil || wsResp.StatusCode != http.StatusNotFound {
		status := 0
		if wsResp != nil {
			status = wsResp.StatusCode
		}
		t.Fatalf("large Cloudflare headers failed with status %d (err=%v), want 404", status, err)
	}
}
