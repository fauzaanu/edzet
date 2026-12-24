package transport

import (
	"context"
	"encoding/hex"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

var (
	relayMaxRooms          = 128
	relayMaxUnmatchedPerIP = 8
	relayUnmatchedTimeout  = 5 * time.Minute
)

// Relay pairs one desktop with one phone per opaque routing identifier. A
// room is a single session: either peer leaving tears down both connections.
// Knowing the identifier grants no authority at either endpoint.
func Relay() http.Handler {
	r := &relay{
		rooms:             make(map[string]*room),
		unmatchedByIP:     make(map[string]int),
		maxRooms:          relayMaxRooms,
		maxUnmatchedPerIP: relayMaxUnmatchedPerIP,
		unmatchedTimeout:  relayUnmatchedTimeout,
	}
	mux := http.NewServeMux()
	mux.Handle("GET /v1/desktop", r)
	mux.Handle("GET /v1/phone", r)
	return mux
}

type relay struct {
	mu                sync.Mutex
	rooms             map[string]*room
	unmatchedByIP     map[string]int
	maxRooms          int
	maxUnmatchedPerIP int
	unmatchedTimeout  time.Duration
}

type room struct {
	ctx             context.Context
	cancel          context.CancelFunc
	desktop, phone  *websocket.Conn
	desktopReserved bool
	phoneReserved   bool
	ready           chan struct{}
	creatorIP       string
	unmatched       bool
}

func clientIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil && host != "" {
		return host
	}
	return remoteAddr
}

func (r *relay) releaseUnmatchedLocked(s *room) {
	if !s.unmatched {
		return
	}
	s.unmatched = false
	if s.creatorIP == "" {
		return
	}
	if n := r.unmatchedByIP[s.creatorIP]; n <= 1 {
		delete(r.unmatchedByIP, s.creatorIP)
	} else {
		r.unmatchedByIP[s.creatorIP] = n - 1
	}
}

func (r *relay) reserve(id, ip string, phone bool) (*room, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.rooms[id]
	if s != nil {
		reserved := s.desktopReserved
		attached := s.desktop != nil
		if phone {
			reserved = s.phoneReserved
			attached = s.phone != nil
		}
		if reserved {
			if !attached {
				// Reject simultaneous mid-upgrade races.
				return nil, http.StatusConflict
			}
			// Preempt stale attached same-role peer cleanly.
			r.releaseUnmatchedLocked(s)
			delete(r.rooms, id)
			s.cancel()
			s = nil
		}
	}
	if s == nil {
		if len(r.rooms) >= r.maxRooms {
			return nil, http.StatusServiceUnavailable
		}
		if ip != "" && r.unmatchedByIP[ip] >= r.maxUnmatchedPerIP {
			return nil, http.StatusTooManyRequests
		}
		ctx, cancel := context.WithCancel(context.Background())
		s = &room{
			ctx:       ctx,
			cancel:    cancel,
			ready:     make(chan struct{}),
			creatorIP: ip,
			unmatched: true,
		}
		r.rooms[id] = s
		if ip != "" {
			r.unmatchedByIP[ip]++
		}
	}
	if phone {
		s.phoneReserved = true
	} else {
		s.desktopReserved = true
	}
	return s, 0
}

func (r *relay) abortReserve(id string, s *room, phone bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if phone {
		s.phoneReserved = false
	} else {
		s.desktopReserved = false
	}
	if !s.desktopReserved && !s.phoneReserved {
		r.releaseUnmatchedLocked(s)
		if r.rooms[id] == s {
			delete(r.rooms, id)
		}
		s.cancel()
	}
}

func (r *relay) attach(s *room, phone bool, c *websocket.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.ctx.Err() != nil {
		return false
	}
	slot := &s.desktop
	if phone {
		slot = &s.phone
	}
	*slot = c
	if s.desktop != nil && s.phone != nil {
		r.releaseUnmatchedLocked(s)
		close(s.ready)
	}
	return true
}

func (r *relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	id := req.Header.Get(roomHeader)
	if raw, err := hex.DecodeString(id); err != nil || len(raw) != 32 || req.Header.Get("Origin") != "" {
		http.Error(w, "invalid relay request", http.StatusBadRequest)
		return
	}
	phone := req.URL.Path == "/v1/phone"
	s, status := r.reserve(id, clientIP(req.RemoteAddr), phone)
	if s == nil {
		http.Error(w, http.StatusText(status), status)
		return
	}
	c, err := websocket.Accept(w, req, nil)
	if err != nil {
		r.abortReserve(id, s, phone)
		return
	}
	defer c.CloseNow()
	if !r.attach(s, phone, c) {
		return
	}
	var wg sync.WaitGroup
	defer func() {
		r.mu.Lock()
		r.releaseUnmatchedLocked(s)
		if r.rooms[id] == s {
			delete(r.rooms, id)
		}
		r.mu.Unlock()
		s.cancel()
		wg.Wait()
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		keepAlive(s.ctx, c, s.cancel)
	}()
	if !phone && r.unmatchedTimeout > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			timer := time.NewTimer(r.unmatchedTimeout)
			defer timer.Stop()
			select {
			case <-s.ready:
			case <-s.ctx.Done():
			case <-timer.C:
				s.cancel()
			}
		}()
	}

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
