// Package transport carries a single, ordered Edzet request/response session
// over an untrusted WebSocket relay. The pairing key must be 32 random bytes.
package transport

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	maxPayload        = 1 << 20
	maxFrame          = maxPayload + 16 // GCM tag
	roomHeader        = "X-Edzet-Room"
	handshakeTimeout  = 10 * time.Second
	writeTimeout      = 30 * time.Second
	keepAliveInterval = 10 * time.Second
	keepAliveTimeout  = 5 * time.Second
	muxWorkers        = 4
	muxMaxPending     = 64
)

var (
	relayBackoffBase       = 1 * time.Second
	relayBackoffMax        = 15 * time.Second
	relayHealthyThreshold  = 10 * time.Second
)

// PairedHooks receives lifecycle callbacks from RunPairedWithHooks.
type PairedHooks struct {
	OnDialError func(err error)
	OnConnected func()
}

// ValidRelayURL accepts an origin only. Cleartext WebSocket is for local tests.
func ValidRelayURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return false
	}
	if strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return false
		}
	}
	return u.Scheme == "wss" || (u.Scheme == "ws" &&
		(u.Hostname() == "127.0.0.1" || u.Hostname() == "::1" || u.Hostname() == "localhost"))
}

// Run maintains the outbound desktop connection until ctx is canceled.
// Each authenticated request is dispatched once, synchronously. Neither
// commands nor replies are retried after a disconnect.
func Run(ctx context.Context, relayURL string, key [32]byte, handle func(context.Context, []byte) []byte) error {
	return RunPaired(ctx, relayURL, func() [32]byte { return key }, handle)
}

// RunPaired fetches the current credential before each relay connection, so
// the bootstrap secret is never reused after successful pairing.
func RunPaired(ctx context.Context, relayURL string, currentKey func() [32]byte, handle func(context.Context, []byte) []byte) error {
	return RunPairedWithHooks(ctx, relayURL, currentKey, handle, PairedHooks{})
}

// RunPairedWithHooks is like RunPaired but reports dial errors and successful
// relay connections to optional hooks, using jittered exponential backoff
// capped at 15s and resetting backoff only after a healthy session (>= 10s).
func RunPairedWithHooks(ctx context.Context, relayURL string, currentKey func() [32]byte, handle func(context.Context, []byte) []byte, hooks PairedHooks) error {
	if !ValidRelayURL(relayURL) || currentKey == nil || currentKey() == [32]byte{} || handle == nil {
		return errors.New("invalid Edzet remote configuration")
	}
	endpoint := strings.TrimSuffix(relayURL, "/") + "/v1/desktop"
	var (
		backoff        time.Duration
		shortAuthCount int
	)
	for ctx.Err() == nil {
		key := currentKey()
		if key == [32]byte{} {
			return errors.New("Edzet remote grant unavailable")
		}
		authenticated := false
		startedAt := time.Now()
		connected, err := runSession(ctx, endpoint, key, func(peer context.Context, data []byte) []byte {
			authenticated = true
			return handle(peer, data)
		}, hooks.OnConnected)
		if ctx.Err() != nil {
			break
		}
		elapsed := time.Since(startedAt)
		if err != nil && hooks.OnDialError != nil {
			hooks.OnDialError(err)
		}
		if connected && elapsed >= relayHealthyThreshold {
			backoff = 0
			shortAuthCount = 0
			// Healthy connection ended (e.g. peer left or relay idle timeout); rejoin immediately.
			continue
		}
		if authenticated && shortAuthCount == 0 {
			// Allow a single immediate rejoin when an authenticated peer disconnects quickly
			// (e.g. phone switching networks right after pairing), while bounding rapid loops.
			shortAuthCount++
			continue
		}
		if backoff <= 0 {
			backoff = relayBackoffBase
		} else {
			backoff = min(backoff*2, relayBackoffMax)
		}
		wait := jitteredDelay(backoff)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

func jitteredDelay(base time.Duration) time.Duration {
	if base <= 0 {
		return 0
	}
	var b [1]byte
	_, _ = rand.Read(b[:])
	// ±20% jitter (0.8x .. 1.2x)
	factor := 0.8 + 0.4*(float64(b[0])/255.0)
	return time.Duration(float64(base) * factor)
}

func runSession(ctx context.Context, endpoint string, key [32]byte, handle func(context.Context, []byte) []byte, onConnected func()) (bool, error) {
	dial, stop := context.WithTimeout(ctx, handshakeTimeout)
	c, _, err := websocket.Dial(dial, endpoint, &websocket.DialOptions{
		HTTPClient: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		HTTPHeader: http.Header{roomHeader: {hex.EncodeToString(derive(key, "edzet-v1-room", nil, nil))}},
	})
	stop()
	if err != nil {
		return false, err
	}
	defer c.CloseNow()
	if onConnected != nil {
		onConnected()
	}
	exchange(ctx, c, key, handle, 0)
	return true, nil
}

func exchange(ctx context.Context, c *websocket.Conn, key [32]byte, handle func(context.Context, []byte) []byte, challengeTimeout time.Duration) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		keepAlive(ctx, c, cancel)
	}()

	c.SetReadLimit(32)
	// An outbound relay can wait for the phone indefinitely. A direct
	// connection already has a peer and must release the slot if it stalls.
	challenge := ctx
	if challengeTimeout > 0 {
		var stop context.CancelFunc
		challenge, stop = context.WithTimeout(ctx, challengeTimeout)
		defer stop()
	}
	phone, ok := readBinary(challenge, c)
	if !ok || len(phone) != 32 {
		return
	}
	var desktop [32]byte
	rand.Read(desktop[:])
	if !writeBinary(ctx, c, desktop[:]) {
		return
	}
	// Fresh contributions from both peers bind keys to this connection.
	request, err := aead(key, "edzet-v1-phone", phone, desktop[:])
	if err != nil {
		return
	}
	response, err := aead(key, "edzet-v1-desktop", phone, desktop[:])
	if err != nil {
		return
	}
	c.SetReadLimit(maxFrame)
	frames := make(chan []byte)
	wg.Add(1)
	go func() {
		defer wg.Done()
		readRequests(ctx, c, frames, cancel)
	}()

	// Reading/decrypting inbound frames stays strictly sequential in readSeq
	// order. Writing/sealing outbound frames is serialized in writeSeq order.
	// Legacy requests without "rid" run sequentially; requests with "rid" run
	// concurrently in a bounded worker pool with fast-lane cancellation.
	var (
		writeMu         sync.Mutex
		writeSeq        uint64
		writeCiphertext []byte
	)
	writeReply := func(reply []byte) bool {
		if len(reply) > maxPayload || ctx.Err() != nil {
			cancel()
			return false
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if ctx.Err() != nil {
			return false
		}
		writeSeq++
		if writeSeq > 1<<20 {
			cancel()
			return false
		}
		var nonce [12]byte
		binary.BigEndian.PutUint64(nonce[4:], writeSeq)
		// Writes are serialized. Only reuse ciphertext storage, never
		// mutate a reply owned by the application.
		writeCiphertext = response.Seal(writeCiphertext[:0], nonce[:], reply, nil)
		if !writeBinaryWithTimeout(ctx, c, writeCiphertext, writeTimeout) {
			cancel()
			return false
		}
		return true
	}

	type flightEntry struct {
		token      uint64
		cancel     context.CancelFunc
		superseded atomic.Bool
	}
	var (
		inFlightMu   sync.Mutex
		inFlight     = make(map[int64]*flightEntry)
		workerSem    = make(chan struct{}, muxWorkers)
		pendingSem   = make(chan struct{}, muxMaxPending)
		cancelAcks   = make(chan []byte, muxMaxPending)
		sessionReady atomic.Bool
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case ack := <-cancelAcks:
				if !writeReply(ack) {
					return
				}
			}
		}
	}()

	pushCh := make(chan []byte, 32)
	peerCtx := withPushSender(ctx, func(frame []byte) bool {
		if ctx.Err() != nil || len(frame) == 0 || len(frame) > maxPayload {
			return false
		}
		cp := make([]byte, len(frame))
		copy(cp, frame)
		select {
		case pushCh <- cp:
			return true
		default:
			return false
		}
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case frame := <-pushCh:
				if !writeReply(frame) {
					return
				}
			}
		}
	}()

	for seq := uint64(1); seq <= 1<<20; seq++ {
		var frame []byte
		select {
		case <-ctx.Done():
			return
		case frame = <-frames:
		}
		var nonce [12]byte
		binary.BigEndian.PutUint64(nonce[4:], seq)
		plain, err := request.Open(frame[:0], nonce[:], frame, nil)
		if err != nil || ctx.Err() != nil {
			return
		}
		op, rid, targetRid, hasRID := peekRequestMeta(plain)
		if !hasRID {
			reply := handle(peerCtx, plain)
			if !isDeniedReply(reply) {
				sessionReady.Store(true)
			}
			if len(reply) > maxPayload || ctx.Err() != nil {
				return
			}
			if !writeReply(reply) {
				return
			}
			continue
		}
		if op == "cancel" {
			inFlightMu.Lock()
			entry, targetActive := inFlight[targetRid]
			if targetActive {
				entry.cancel()
			}
			inFlightMu.Unlock()
			if !sessionReady.Load() && !targetActive {
				// Never bypass connection-level session auth/initialization with a synthetic cancel ack.
				reply := handle(peerCtx, plain)
				if len(reply) > maxPayload || ctx.Err() != nil {
					return
				}
				reply = EnsureRID(reply, rid)
				if len(reply) > maxPayload || !writeReply(reply) {
					return
				}
				continue
			}
			ack := cancelAckReply(rid)
			select {
			case cancelAcks <- ack:
			case <-ctx.Done():
				return
			}
			continue
		}
		select {
		case pendingSem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		reqCtx, reqCancel := context.WithCancel(ctx)
		token := seq
		entry := &flightEntry{token: token, cancel: reqCancel}
		inFlightMu.Lock()
		if prev, exists := inFlight[rid]; exists {
			prev.superseded.Store(true)
			prev.cancel()
		}
		inFlight[rid] = entry
		inFlightMu.Unlock()

		wg.Add(1)
		go func(reqPlain []byte, reqRID int64, ent *flightEntry, rCtx context.Context, rCancel context.CancelFunc) {
			defer wg.Done()
			defer func() {
				inFlightMu.Lock()
				if cur, ok := inFlight[reqRID]; ok && cur.token == ent.token {
					delete(inFlight, reqRID)
				}
				inFlightMu.Unlock()
				rCancel()
				<-pendingSem
			}()
			select {
			case workerSem <- struct{}{}:
				defer func() { <-workerSem }()
			case <-rCtx.Done():
				if ctx.Err() == nil && !ent.superseded.Load() {
					writeReply(cancelledReply(reqRID))
				}
				return
			}
			reply := handle(withPeerContext(rCtx, peerCtx), reqPlain)
			if !isDeniedReply(reply) {
				sessionReady.Store(true)
			}
			if ctx.Err() != nil {
				return
			}
			if rCtx.Err() != nil {
				if !ent.superseded.Load() {
					writeReply(cancelledReply(reqRID))
				}
				return
			}
			if len(reply) > maxPayload {
				cancel()
				return
			}
			reply = EnsureRID(reply, reqRID)
			if len(reply) > maxPayload {
				cancel()
				return
			}
			writeReply(reply)
		}(plain, rid, entry, reqCtx, reqCancel)
	}
}

func isDeniedReply(reply []byte) bool {
	if len(reply) == 0 || reply[0] != FrameJSON {
		return false
	}
	if !bytes.Contains(reply, []byte(`"denied"`)) {
		return false
	}
	var msg struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	return json.Unmarshal(reply, &msg) == nil && !msg.OK && msg.Error == "denied"
}

func cancelAckReply(rid int64) []byte {
	b := make([]byte, 0, 48)
	b = append(b, `{"ok":true,"op":"cancel","rid":`...)
	b = strconv.AppendInt(b, rid, 10)
	b = append(b, '}')
	return b
}

func cancelledReply(rid int64) []byte {
	b := make([]byte, 0, 56)
	b = append(b, `{"ok":false,"error":"cancelled","rid":`...)
	b = strconv.AppendInt(b, rid, 10)
	b = append(b, '}')
	return b
}

// Keep reading while desktop navigation is pending. Losing the phone then
// cancels the handler, including its wait for a renderer response.
func readRequests(ctx context.Context, c *websocket.Conn, frames chan<- []byte, cancel context.CancelFunc) {
	defer cancel()
	idle := handshakeTimeout
	for {
		wait, stop := context.WithTimeout(ctx, idle)
		frame, ok := readBinary(wait, c)
		stop()
		if !ok {
			return
		}
		select {
		case <-ctx.Done():
			return
		case frames <- frame:
		}
		idle = 15 * time.Minute
	}
}

// HMAC acts as a PRF on a uniformly random key. Labels separate routing,
// request and reply keys. Both nonces have fixed lengths.
func derive(key [32]byte, label string, phone, desktop []byte) []byte {
	m := hmac.New(sha256.New, key[:])
	m.Write([]byte(label))
	m.Write(phone)
	m.Write(desktop)
	return m.Sum(nil)
}

func aead(key [32]byte, label string, phone, desktop []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(derive(key, label, phone, desktop))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func readBinary(ctx context.Context, c *websocket.Conn) ([]byte, bool) {
	kind, data, err := c.Read(ctx)
	return data, err == nil && kind == websocket.MessageBinary
}

func writeBinary(ctx context.Context, c *websocket.Conn, data []byte) bool {
	return writeBinaryWithTimeout(ctx, c, data, handshakeTimeout)
}

func writeBinaryWithTimeout(ctx context.Context, c *websocket.Conn, data []byte, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return c.Write(ctx, websocket.MessageBinary, data) == nil
}

func keepAlive(ctx context.Context, c *websocket.Conn, cancel context.CancelFunc) {
	ticker := time.NewTicker(keepAliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ping, stop := context.WithTimeout(ctx, keepAliveTimeout)
			err := c.Ping(ping)
			stop()
			if err != nil {
				cancel()
				return
			}
		}
	}
}
