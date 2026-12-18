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

	// Bound memory to one frame in flight in each direction. Smoothly pace
	// bursts using token buckets instead of abruptly disconnecting peers.
	c.SetReadLimit(maxFrame)
	byteBucket := newTokenBucket(16<<20, 8<<20)
	frameBucket := newTokenBucket(128, 64)
	for {
		data, ok := readBinary(s.ctx, c)
		if !ok {
			return
		}
		if !frameBucket.wait(s.ctx, 1) || !byteBucket.wait(s.ctx, float64(len(data))) {
			return
		}
		if !writeBinaryWithTimeout(s.ctx, dst, data, writeTimeout) {
			return
		}
	}
}

type tokenBucket struct {
	tokens float64
	cap    float64
	rate   float64
	last   time.Time
}

func newTokenBucket(capacity, ratePerSec float64) *tokenBucket {
	return &tokenBucket{
		tokens: capacity,
		cap:    capacity,
		rate:   ratePerSec,
		last:   time.Now(),
	}
}

func (b *tokenBucket) wait(ctx context.Context, cost float64) bool {
	now := time.Now()
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = min(b.cap, b.tokens+elapsed*b.rate)
		b.last = now
	}
	b.tokens -= cost
	if b.tokens >= 0 {
		return true
	}
	delay := time.Duration((-b.tokens / b.rate) * float64(time.Second))
	if delay <= 0 {
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		b.last = time.Now()
		b.tokens = 0
		return true
	}
}
