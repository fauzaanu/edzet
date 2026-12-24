package transport

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type directSlot struct {
	mu         sync.Mutex
	cancelPrev context.CancelFunc
	donePrev   chan struct{}
}

// ServeDirect accepts only the phone side of the encrypted protocol. No
// desktop services or general-purpose relay routes are mounted here.
func ServeDirect(ctx context.Context, listener net.Listener, currentKey func() [32]byte, handle func(context.Context, []byte) []byte) error {
	ctx, cancel := context.WithCancel(ctx)
	var slot directSlot
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/phone", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" {
			http.NotFound(w, r)
			return
		}
		if ctx.Err() != nil {
			return
		}
		key := currentKey()
		if key == [32]byte{} {
			http.NotFound(w, r)
			return
		}
		expected := hex.EncodeToString(derive(key, "edzet-v1-room", nil, nil))
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(roomHeader)), []byte(expected)) != 1 {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()

		slot.mu.Lock()
		prevCancel, prevDone := slot.cancelPrev, slot.donePrev
		if prevCancel != nil {
			prevCancel()
		}
		slot.mu.Unlock()

		if prevDone != nil {
			wait := time.NewTimer(2 * time.Second)
			select {
			case <-prevDone:
			case <-ctx.Done():
			case <-wait.C:
			}
			wait.Stop()
		}

		slot.mu.Lock()
		if ctx.Err() != nil {
			slot.mu.Unlock()
			return
		}
		connCtx, connCancel := context.WithCancel(ctx)
		connDone := make(chan struct{})
		slot.cancelPrev = connCancel
		slot.donePrev = connDone
		slot.mu.Unlock()

		defer func() {
			connCancel()
			slot.mu.Lock()
			if slot.donePrev == connDone {
				slot.cancelPrev = nil
				slot.donePrev = nil
			}
			slot.mu.Unlock()
			close(connDone)
		}()

		exchange(connCtx, c, key, handle, handshakeTimeout)
	})
	srv := http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10, IdleTimeout: 5 * time.Second}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	err := srv.Serve(listener)
	stop()
	cancel()
	// HTTP shutdown excludes hijacked connections. Wait for the WebSocket
	// handler to release its workspace before returning to desktop shutdown.
	slot.mu.Lock()
	donePrev := slot.donePrev
	slot.mu.Unlock()
	if donePrev != nil {
		<-donePrev
	}
	return err
}
