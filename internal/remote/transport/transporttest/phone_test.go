package transporttest

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/remote/transport"
	"github.com/coder/websocket"
)

func desktop(t *testing.T, handle func(context.Context, []byte) []byte) (context.Context, string, [32]byte) {
	t.Helper()
	var key [32]byte
	rand.Read(key[:])
	server := httptest.NewServer(transport.Relay())
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- transport.Run(ctx, url, key, handle) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("desktop did not stop cleanly: %v", err)
		}
		server.Close()
	})
	return ctx, url, key
}

func TestEncryptedRoundTrip(t *testing.T) {
	ctx, url, key := desktop(t, func(_ context.Context, data []byte) []byte {
		return append([]byte("reply: "), data...)
	})
	p, err := Dial(ctx, url, key)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, request := range [][]byte{[]byte("list"), []byte("ދިވެހި"), bytes.Repeat([]byte("x"), (1<<20)-7)} {
		reply, err := p.Request(ctx, request)
		if err != nil || !bytes.Equal(reply, append([]byte("reply: "), request...)) {
			t.Fatalf("round trip failed: %v", err)
		}
	}
}

func TestRejectUnauthenticatedAndOutOfOrderFrames(t *testing.T) {
	for _, attack := range []string{"wrong-key", "reflection", "tamper", "out-of-order", "duplicate", "plaintext"} {
		t.Run(attack, func(t *testing.T) {
			var calls atomic.Int32
			ctx, url, key := desktop(t, func(_ context.Context, data []byte) []byte {
				calls.Add(1)
				return data
			})
			auth := key
			if attack == "wrong-key" {
				auth[0] ^= 1 // Know the room, but not the pairing key.
			}
			p, err := dial(ctx, url, key, auth, [32]byte{4})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			var iv [12]byte
			iv[11] = 1
			var want int32
			message := []byte("open")
			frame := p.send.Seal(nil, iv[:], message, nil)
			switch attack {
			case "reflection":
				frame = p.receive.Seal(nil, iv[:], message, nil)
			case "tamper":
				frame[0] ^= 1
			case "out-of-order":
				iv[11]++
				frame = p.send.Seal(nil, iv[:], message, nil)
			case "duplicate":
				if _, err := p.Request(ctx, message); err != nil {
					t.Fatal(err)
				}
				want = 1
			case "plaintext":
				frame = message
			}
			if err := p.socket.Write(ctx, websocket.MessageBinary, frame); err != nil {
				t.Fatal(err)
			}
			if _, _, err := p.socket.Read(ctx); err == nil || ctx.Err() != nil {
				t.Fatal("bad frame did not immediately terminate connection")
			}
			if calls.Load() != want {
				t.Fatalf("handler invoked %d times", calls.Load())
			}
		})
	}
}

func TestReconnectRejectsPreviousSession(t *testing.T) {
	var calls atomic.Int32
	ctx, url, key := desktop(t, func(_ context.Context, data []byte) []byte {
		calls.Add(1)
		return data
	})
	challenge := [32]byte{3}
	first, err := dial(ctx, url, key, key, challenge)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("open")
	if _, err := first.Request(ctx, data); err != nil {
		t.Fatal(err)
	}
	// Replay the same challenge and captured command to a fresh desktop session.
	var nonce [12]byte
	nonce[11] = 1
	replay := first.send.Seal(nil, nonce[:], data, nil)
	first.Close()
	var p *Phone
	for ctx.Err() == nil {
		p, err = dial(ctx, url, key, key, challenge)
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p == nil {
		t.Fatal("could not reconnect")
	}
	defer p.Close()
	if err := p.socket.Write(ctx, websocket.MessageBinary, replay); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.socket.Read(ctx); err == nil || ctx.Err() != nil || calls.Load() != 1 {
		t.Fatal("old command not rejected")
	}
}

func TestDisconnectCancelsPendingNavigation(t *testing.T) {
	waiting, stopped := make(chan struct{}), make(chan struct{})
	ctx, url, key := desktop(t, func(ctx context.Context, data []byte) []byte {
		close(waiting)
		<-ctx.Done()
		close(stopped)
		return nil
	})
	p, err := Dial(ctx, url, key)
	if err != nil {
		t.Fatal(err)
	}
	go p.Request(ctx, []byte("open"))
	select {
	case <-waiting:
	case <-ctx.Done():
		t.Fatal("command not received")
	}
	p.Close()
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("handler not canceled on disconnect")
	}
}

func TestRelayReconnectUsesRotatedKey(t *testing.T) {
	server := httptest.NewServer(transport.Relay())
	defer server.Close()
	endpoint := "ws" + strings.TrimPrefix(server.URL, "http")
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	var bootstrap, resume [32]byte
	rand.Read(bootstrap[:])
	rand.Read(resume[:])
	var rotated atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = transport.RunPaired(ctx, endpoint, func() [32]byte {
			if rotated.Load() {
				return resume
			}
			return bootstrap
		}, func(_ context.Context, request []byte) []byte {
			rotated.Store(true)
			return request
		})
	}()
	defer func() { cancel(); <-done }()
	for _, key := range [][32]byte{bootstrap, resume} {
		phone, err := Dial(ctx, endpoint, key)
		if err != nil {
			t.Fatal("relay handshake failed")
		}
		reply, err := phone.Request(ctx, []byte("list"))
		phone.Close()
		if err != nil || string(reply) != "list" {
			t.Fatal("relay request failed")
		}
	}
}
