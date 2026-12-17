package transport

import (
	"context"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Relay pairs one desktop with one phone per opaque routing identifier. A
// room is a single session: either peer leaving tears down both connections.
// Knowing the identifier grants no authority at either endpoint.
func Relay() http.Handler {
	r := &relay{rooms: make(map[string]*room)}
	mux := http.NewServeMux()
	mux.Handle("GET /v1/desktop", r)
	mux.Handle("GET /v1/phone", r)
	return mux
}

type relay struct {
	mu    sync.Mutex
	rooms map[string]*room
}

type room struct {
	ctx            context.Context
	cancel         context.CancelFunc
	desktop, phone *websocket.Conn
	ready          chan struct{}
}

func (r *relay) join(id string, phone bool, c *websocket.Conn) *room {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.rooms[id]
	if s == nil {
		if len(r.rooms) >= 128 {
			return nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		s = &room{ctx: ctx, cancel: cancel, ready: make(chan struct{})}
		r.rooms[id] = s
	}
	slot := &s.desktop
	if phone {
		slot = &s.phone
	}
	if *slot != nil {
		return nil
	}
	*slot = c
	if s.desktop != nil && s.phone != nil {
		close(s.ready)
	}
	return s
}

func (r *relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	id := req.Header.Get(roomHeader)
	if raw, err := hex.DecodeString(id); err != nil || len(raw) != 32 || req.Header.Get("Origin") != "" {
		http.Error(w, "invalid relay request", http.StatusBadRequest)
		return
	}
	c, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	phone := req.URL.Path == "/v1/phone"
	s := r.join(id, phone, c)
	if s == nil {
		return
	}
	defer func() {
		r.mu.Lock()
		if r.rooms[id] == s {
			delete(r.rooms, id)
		}
		r.mu.Unlock()
		s.cancel()
	}()
	go keepAlive(s.ctx, c, s.cancel)

	// The phone sends its public challenge first. If it arrives before the
	// desktop, wait briefly for a match. Never queue offline commands.
	first := s.ctx
	if phone {
		var stop context.CancelFunc
		first, stop = context.WithTimeout(first, 8*time.Second)
		defer stop()
	}
	c.SetReadLimit(32)
	challenge, ok := readBinary(first, c)
	if !ok || len(challenge) != 32 {
		return
	}
	if phone {
		select {
		case <-first.Done():
			return
		case <-s.ready:
		}
	} else {
		select {
		case <-s.ready:
		default:
			return // A desktop must never initiate the handshake.
		}
	}
	dst := s.phone
	if phone {
		dst = s.desktop
	}
	if !writeBinary(s.ctx, dst, challenge) {
		return
	}

	// Bound memory to one frame in flight in each direction. Disconnect
	// flooding senders instead of growing an outbound queue.
	c.SetReadLimit(maxFrame)
	start := time.Now()
	bytes, frames := 0, 0
	for {
		data, ok := readBinary(s.ctx, c)
		if !ok {
			return
		}
		if time.Since(start) >= time.Second {
			start, bytes, frames = time.Now(), 0, 0
		}
		bytes += len(data)
		frames++
		if frames > 64 || bytes > 8<<20 || !writeBinary(s.ctx, dst, data) {
			return
		}
	}
}
