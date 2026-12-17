package transport_test

import (
	"context"
	"crypto/rand"
	"net"
	"strings"
	"testing"
	"time"

	"edzet/internal/remote/transport"
	"edzet/internal/remote/transport/transporttest"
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
	if other, err := transporttest.Dial(ctx, url, key); err == nil {
		other.Close()
		t.Fatal("second connection accepted")
	}
	data := strings.Repeat("ދ", 512)
	if reply, err := p.Request(ctx, []byte(data)); err != nil || string(reply) != data {
		t.Fatal("direct encrypted request failed")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("listener did not stop")
	}
}
