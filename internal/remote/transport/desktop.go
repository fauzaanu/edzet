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
	"time"

	"github.com/coder/websocket"
)

const (
	maxPayload       = 1 << 20
	maxFrame         = maxPayload + 16 // GCM tag
	roomHeader       = "X-Edzet-Room"
	handshakeTimeout = 10 * time.Second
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

	// One request and one reply share a sequence number under distinct keys.
	// A missing, duplicate, reordered or altered frame ends the session.
	var ciphertext []byte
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
		reply := handle(ctx, plain)
		if len(reply) > maxPayload || ctx.Err() != nil {
			return
		}
		// Writes are synchronous. Only reuse ciphertext storage, never
		// mutate a reply owned by the application.
		ciphertext = response.Seal(ciphertext[:0], nonce[:], reply, nil)
		if !writeBinary(ctx, c, ciphertext) {
			return
		}
	}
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
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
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
