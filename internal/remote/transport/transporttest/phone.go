// Package transporttest provides a synchronous phone peer for local Edzet
// integration tests. It independently implements the Android wire format.
package transporttest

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
	"strings"

	"github.com/coder/websocket"
)

type Phone struct {
	socket        *websocket.Conn
	send, receive cipher.AEAD
	sendSeq       uint64
	recvSeq       uint64
}

func Dial(ctx context.Context, relayURL string, key [32]byte) (*Phone, error) {
	var challenge [32]byte
	rand.Read(challenge[:])
	return dial(ctx, relayURL, key, key, challenge)
}

func dial(ctx context.Context, relayURL string, roomKey, key, challenge [32]byte) (*Phone, error) {
	mac := hmac.New(sha256.New, roomKey[:])
	mac.Write([]byte("edzet-v1-room"))
	c, _, err := websocket.Dial(ctx, strings.TrimSuffix(relayURL, "/")+"/v1/phone", &websocket.DialOptions{
		HTTPHeader: http.Header{"X-Edzet-Room": {hex.EncodeToString(mac.Sum(nil))}},
		HTTPClient: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	})
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(32)
	if err := c.Write(ctx, websocket.MessageBinary, challenge[:]); err != nil {
		c.CloseNow()
		return nil, err
	}
	kind, reply, err := c.Read(ctx)
	if err != nil || kind != websocket.MessageBinary || len(reply) != 32 {
		c.CloseNow()
		return nil, errors.New("invalid desktop challenge")
	}
	c.SetReadLimit((1 << 20) + 16)
	direction := func(role string) cipher.AEAD {
		m := hmac.New(sha256.New, key[:])
		m.Write([]byte("edzet-v1-" + role))
		m.Write(challenge[:])
		m.Write(reply)
		block, _ := aes.NewCipher(m.Sum(nil))
		a, _ := cipher.NewGCM(block)
		return a
	}
	return &Phone{socket: c, send: direction("phone"), receive: direction("desktop")}, nil
}

func (p *Phone) Request(ctx context.Context, data []byte) ([]byte, error) {
	p.sendSeq++
	var iv [12]byte
	binary.BigEndian.PutUint64(iv[4:], p.sendSeq)
	if err := p.socket.Write(ctx, websocket.MessageBinary, p.send.Seal(nil, iv[:], data, nil)); err != nil {
		return nil, err
	}
	return p.Read(ctx)
}

func (p *Phone) Read(ctx context.Context) ([]byte, error) {
	kind, data, err := p.socket.Read(ctx)
	if err != nil {
		return nil, err
	}
	if kind != websocket.MessageBinary {
		return nil, errors.New("invalid reply type")
	}
	p.recvSeq++
	var iv [12]byte
	binary.BigEndian.PutUint64(iv[4:], p.recvSeq)
	return p.receive.Open(nil, iv[:], data, nil)
}

func (p *Phone) Close() error {
	return p.socket.CloseNow()
}
