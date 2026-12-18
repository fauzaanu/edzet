// Package transport carries a single, ordered Edzet request/response session
// over an untrusted WebSocket relay. The pairing key must be 32 random bytes.
package transport

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	maxPayload       = 1 << 20
	maxFrame         = maxPayload + 16 // GCM tag
	roomHeader       = "X-Edzet-Room"
	handshakeTimeout = 10 * time.Second
	writeTimeout     = 30 * time.Second
	muxWorkers       = 4
	muxMaxPending    = 64
)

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
	if !ValidRelayURL(relayURL) || currentKey == nil || currentKey() == [32]byte{} || handle == nil {
		return errors.New("invalid Edzet remote configuration")
	}
	endpoint := strings.TrimSuffix(relayURL, "/") + "/v1/desktop"
	for ctx.Err() == nil {
		key := currentKey()
		if key == [32]byte{} {
			return errors.New("Edzet remote grant unavailable")
		}
		// Immediately rejoin after an authenticated peer leaves. Retain
		// backoff for failed dials and unauthenticated disconnects.
		authenticated := false
		runSession(ctx, endpoint, key, func(peer context.Context, data []byte) []byte {
			authenticated = true
			return handle(peer, data)
		})
		if authenticated {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return ctx.Err()
}

func runSession(ctx context.Context, endpoint string, key [32]byte, handle func(context.Context, []byte) []byte) {
	dial, stop := context.WithTimeout(ctx, handshakeTimeout)
	c, _, err := websocket.Dial(dial, endpoint, &websocket.DialOptions{
		HTTPClient: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		HTTPHeader: http.Header{roomHeader: {hex.EncodeToString(derive(key, "edzet-v1-room", nil, nil))}},
	})
	stop()
	if err != nil {
		return
	}
	defer c.CloseNow()
	exchange(ctx, c, key, handle, 0)
}

func exchange(ctx context.Context, c *websocket.Conn, key [32]byte, handle func(context.Context, []byte) []byte, challengeTimeout time.Duration) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go keepAlive(ctx, c, cancel)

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
	go readRequests(ctx, c, frames, cancel)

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
		token  uint64
		cancel context.CancelFunc
	}
	var (
		inFlightMu sync.Mutex
		inFlight   = make(map[int64]flightEntry)
		workerSem  = make(chan struct{}, muxWorkers)
		pendingSem = make(chan struct{}, muxMaxPending)
		cancelAcks = make(chan []byte, 32)
		wg         sync.WaitGroup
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
	defer func() {
		cancel()
		wg.Wait()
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
			reply := handle(ctx, plain)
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
			if entry, ok := inFlight[targetRid]; ok {
				entry.cancel()
			}
			inFlightMu.Unlock()
			ack := cancelAckReply(rid)
			select {
			case cancelAcks <- ack:
			default:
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
		inFlightMu.Lock()
		if prev, exists := inFlight[rid]; exists {
			prev.cancel()
		}
		inFlight[rid] = flightEntry{token: token, cancel: reqCancel}
		inFlightMu.Unlock()

		wg.Add(1)
		go func(reqPlain []byte, reqRID int64, tok uint64, rCtx context.Context, rCancel context.CancelFunc) {
			defer wg.Done()
			defer func() {
				inFlightMu.Lock()
				if cur, ok := inFlight[reqRID]; ok && cur.token == tok {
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
				if ctx.Err() == nil {
					writeReply(cancelledReply(reqRID))
				}
				return
			}
			reply := handle(withPeerContext(rCtx, ctx), reqPlain)
			if ctx.Err() != nil {
				return
			}
			if rCtx.Err() != nil {
				writeReply(cancelledReply(reqRID))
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
		}(plain, rid, token, reqCtx, reqCancel)
	}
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
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ping, stop := context.WithTimeout(ctx, 20*time.Second)
			err := c.Ping(ping)
			stop()
			if err != nil {
				cancel()
				return
			}
		}
	}
}
