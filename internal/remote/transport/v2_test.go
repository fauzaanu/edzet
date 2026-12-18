package transport

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestFramePackUnpackAndRID(t *testing.T) {
	// Legacy small JSON stays 0x7B.
	small := []byte(`{"ok":true}`)
	if packed := PackJSON(small, true); !bytes.Equal(packed, small) || packed[0] != FrameJSON {
		t.Fatalf("small payload should stay 0x7B, got %x", packed[0])
	}
	// Large compressible JSON uses 0x01 when gzip allowed.
	big := []byte(`{"ok":true,"data":"` + strings.Repeat("abcdefgh", 200) + `"}`)
	gz := PackJSON(big, true)
	if gz[0] != FrameGzipJSON || len(gz) >= len(big) {
		t.Fatalf("expected 0x01 gzip frame smaller than %d, got kind=%x len=%d", len(big), gz[0], len(gz))
	}
	hdr, bin, kind, err := UnpackFrame(gz, MaxFramePayload)
	if err != nil || kind != FrameGzipJSON || bin != nil || !bytes.Equal(hdr, big) {
		t.Fatalf("unpack 0x01 failed: err=%v kind=%x", err, kind)
	}
	// Unpack rejects gzip bombs exceeding maxDecoded.
	if _, _, _, err := UnpackFrame(gz, 100); err == nil {
		t.Fatal("expected limit error on oversized gunzip")
	}

	// Binary frame 0x02 (raw) and 0x03 (gzipped binary).
	meta := []byte(`{"ok":true,"format":"page_v2"}`)
	rawBin := bytes.Repeat([]byte("PDF-PAGE-DATA-"), 200)
	f2, ok := PackBinary(meta, rawBin, false)
	if !ok || f2[0] != FrameBinary {
		t.Fatalf("expected 0x02 frame, ok=%v", ok)
	}
	h2, b2, k2, err := UnpackFrame(f2, MaxFramePayload)
	if err != nil || k2 != FrameBinary || !bytes.Equal(h2, meta) || !bytes.Equal(b2, rawBin) {
		t.Fatalf("unpack 0x02 failed: err=%v", err)
	}
	f3, ok := PackBinary(meta, rawBin, true)
	if !ok || f3[0] != FrameGzipBinary || len(f3) >= len(f2) {
		t.Fatalf("expected smaller 0x03 frame, ok=%v kind=%x", ok, f3[0])
	}
	h3, b3, k3, err := UnpackFrame(f3, MaxFramePayload)
	if err != nil || k3 != FrameGzipBinary || !bytes.Equal(h3, meta) || !bytes.Equal(b3, rawBin) {
		t.Fatalf("unpack 0x03 failed: err=%v", err)
	}

	// EnsureRID injects rid into 0x7B and 0x02/0x03 headers without duplicating.
	withRID := EnsureRID(f2, 77)
	hWith, bWith, _, err := UnpackFrame(withRID, MaxFramePayload)
	if err != nil || !bytes.Equal(bWith, rawBin) || !bytes.Contains(hWith, []byte(`"rid":77`)) {
		t.Fatalf("EnsureRID on 0x02 failed: %s err=%v", hWith, err)
	}
	again := EnsureRID(withRID, 77)
	if !bytes.Equal(again, withRID) {
		t.Fatal("EnsureRID duplicated rid")
	}
	// EnsureRID also handles 0x01 FrameGzipJSON safely.
	gzWithRID := EnsureRID(gz, 88)
	if len(gzWithRID) == 0 || gzWithRID[0] != FrameGzipJSON {
		t.Fatalf("expected 0x01 from EnsureRID(gz), got 0x%x", gzWithRID[0])
	}
	hGz, _, _, err := UnpackFrame(gzWithRID, MaxFramePayload)
	if err != nil || !bytes.Contains(hGz, []byte(`"rid":88`)) {
		t.Fatalf("EnsureRID on 0x01 failed: err=%v hdr=%s", err, hGz)
	}
	if !bytes.Equal(EnsureRID(gzWithRID, 88), gzWithRID) {
		t.Fatal("EnsureRID duplicated rid on 0x01")
	}
}

type muxClient struct {
	c       *websocket.Conn
	send    cipher.AEAD
	recv    cipher.AEAD
	sendMu  sync.Mutex
	sendSeq uint64
	recvSeq uint64
}

func dialMuxClient(t *testing.T, ctx context.Context, endpoint string, key [32]byte) *muxClient {
	t.Helper()
	var challenge [32]byte
	rand.Read(challenge[:])
	room := hex.EncodeToString(derive(key, "edzet-v1-room", nil, nil))
	c, _, err := websocket.Dial(ctx, strings.TrimSuffix(endpoint, "/")+"/v1/phone", &websocket.DialOptions{
		HTTPHeader: http.Header{roomHeader: {room}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	c.SetReadLimit(32)
	if err := c.Write(ctx, websocket.MessageBinary, challenge[:]); err != nil {
		t.Fatalf("challenge write: %v", err)
	}
	_, desktop, err := c.Read(ctx)
	if err != nil || len(desktop) != 32 {
		t.Fatalf("desktop challenge: %v", err)
	}
	c.SetReadLimit(maxFrame)
	mk := func(label string) cipher.AEAD {
		block, _ := aes.NewCipher(derive(key, label, challenge[:], desktop))
		a, _ := cipher.NewGCM(block)
		return a
	}
	return &muxClient{c: c, send: mk("edzet-v1-phone"), recv: mk("edzet-v1-desktop")}
}

func (m *muxClient) sendFrame(ctx context.Context, plain []byte) error {
	m.sendMu.Lock()
	defer m.sendMu.Unlock()
	m.sendSeq++
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], m.sendSeq)
	return m.c.Write(ctx, websocket.MessageBinary, m.send.Seal(nil, nonce[:], plain, nil))
}

func (m *muxClient) recvFrame(ctx context.Context) ([]byte, error) {
	_, ct, err := m.c.Read(ctx)
	if err != nil {
		return nil, err
	}
	m.recvSeq++
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], m.recvSeq)
	return m.recv.Open(nil, nonce[:], ct, nil)
}

func TestMultiplexingAndCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	var key [32]byte
	rand.Read(key[:])
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "ws://" + l.Addr().String()

	slowStarted := make(chan struct{}, 2)
	slowCancelled := make(chan struct{}, 1)
	releaseSlow := make(chan struct{})
	var peer1, peer2 context.Context
	var peerMu sync.Mutex

	handle := func(reqCtx context.Context, plain []byte) []byte {
		var msg struct {
			Op  string `json:"op"`
			RID int64  `json:"rid"`
		}
		_ = json.Unmarshal(plain, &msg)
		peerMu.Lock()
		if msg.Op == "slow" {
			peer1 = PeerContext(reqCtx)
		} else if msg.Op == "fast" {
			peer2 = PeerContext(reqCtx)
		}
		peerMu.Unlock()

		switch msg.Op {
		case "slow":
			slowStarted <- struct{}{}
			select {
			case <-releaseSlow:
				return []byte(`{"ok":true,"from":"slow"}`)
			case <-reqCtx.Done():
				slowCancelled <- struct{}{}
				return []byte(`{"ok":false,"error":"cancelled"}`)
			}
		case "fast":
			return []byte(`{"ok":true,"from":"fast"}`)
		default:
			return []byte(`{"ok":true}`)
		}
	}

	srvCtx, stopSrv := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ServeDirect(srvCtx, l, func() [32]byte { return key }, handle)
	}()
	defer func() { stopSrv(); <-done }()

	client := dialMuxClient(t, ctx, endpoint, key)
	defer client.c.CloseNow()

	// 1. Out-of-order completion: rid 1 blocks, rid 2 finishes first!
	if err := client.sendFrame(ctx, []byte(`{"op":"slow","rid":1}`)); err != nil {
		t.Fatal(err)
	}
	<-slowStarted
	if err := client.sendFrame(ctx, []byte(`{"op":"fast","rid":2}`)); err != nil {
		t.Fatal(err)
	}
	firstReply, err := client.recvFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var r1 struct {
		OK   bool   `json:"ok"`
		From string `json:"from"`
		RID  int64  `json:"rid"`
	}
	if json.Unmarshal(firstReply, &r1) != nil || !r1.OK || r1.From != "fast" || r1.RID != 2 {
		t.Fatalf("expected fast rid=2 first, got %s", firstReply)
	}
	close(releaseSlow)
	secondReply, err := client.recvFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var r2 struct {
		OK   bool   `json:"ok"`
		From string `json:"from"`
		RID  int64  `json:"rid"`
	}
	if json.Unmarshal(secondReply, &r2) != nil || !r2.OK || r2.From != "slow" || r2.RID != 1 {
		t.Fatalf("expected slow rid=1 second, got %s", secondReply)
	}
	peerMu.Lock()
	samePeer := peer1 != nil && peer1 == peer2
	peerMu.Unlock()
	if !samePeer {
		t.Fatal("PeerContext must return identical connection peer for multiplexed requests")
	}

	// 2. Fast-lane cancellation of an in-flight request!
	releaseSlow = make(chan struct{})
	if err := client.sendFrame(ctx, []byte(`{"op":"slow","rid":10}`)); err != nil {
		t.Fatal(err)
	}
	<-slowStarted
	if err := client.sendFrame(ctx, []byte(`{"op":"cancel","rid":10}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-slowCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel did not cancel in-flight handler context")
	}
	// Expect both cancel ack and cancelled response with rid=10.
	gotCancelAck, gotCancelled := false, false
	for range 2 {
		msg, err := client.recvFrame(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			OK    bool   `json:"ok"`
			Op    string `json:"op"`
			Error string `json:"error"`
			RID   int64  `json:"rid"`
		}
		if json.Unmarshal(msg, &m) != nil || m.RID != 10 {
			t.Fatalf("unexpected cancel reply: %s", msg)
		}
		if m.OK && m.Op == "cancel" {
			gotCancelAck = true
		} else if !m.OK && m.Error == "cancelled" {
			gotCancelled = true
		}
	}
	if !gotCancelAck || !gotCancelled {
		t.Fatalf("missing cancel ack (%v) or cancelled (%v)", gotCancelAck, gotCancelled)
	}
}

func TestDuplicateRIDNoCollidingCancelledAndInvalidRID(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	var key [32]byte
	rand.Read(key[:])
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "ws://" + l.Addr().String()

	firstStarted := make(chan struct{}, 1)
	firstCancelled := make(chan struct{}, 1)
	handle := func(reqCtx context.Context, plain []byte) []byte {
		var msg struct {
			Op  string `json:"op"`
			RID int64  `json:"rid"`
			Tag string `json:"tag"`
		}
		_ = json.Unmarshal(plain, &msg)
		switch msg.Op {
		case "slow":
			firstStarted <- struct{}{}
			<-reqCtx.Done()
			firstCancelled <- struct{}{}
			return []byte(`{"ok":false,"error":"cancelled"}`)
		case "fast":
			return []byte(`{"ok":true,"tag":"` + msg.Tag + `"}`)
		case "cancel":
			return []byte(`{"ok":false,"error":"denied"}`)
		default:
			return []byte(`{"ok":true,"op":"` + msg.Op + `"}`)
		}
	}

	srvCtx, stopSrv := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = ServeDirect(srvCtx, l, func() [32]byte { return key }, handle)
	}()
	defer func() { stopSrv(); <-done }()

	client := dialMuxClient(t, ctx, endpoint, key)
	defer client.c.CloseNow()

	// 1. Unauthenticated fast-lane cancel as first frame must route through handle (not synthetic ok:true).
	if err := client.sendFrame(ctx, []byte(`{"op":"cancel","rid":1}`)); err != nil {
		t.Fatal(err)
	}
	denyMsg, err := client.recvFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var deny struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		RID   int64  `json:"rid"`
	}
	if json.Unmarshal(denyMsg, &deny) != nil || deny.OK || deny.Error != "denied" || deny.RID != 1 {
		t.Fatalf("unauthenticated cancel bypassed handle: %s", denyMsg)
	}

	// 2. rid <= 0 must be treated as non-multiplexed (rejected by peekRequestMeta).
	if _, _, _, has := peekRequestMeta([]byte(`{"op":"fast","rid":0}`)); has {
		t.Fatal("rid=0 should not be treated as multiplexed")
	}
	if _, _, _, has := peekRequestMeta([]byte(`{"op":"fast","rid":-3}`)); has {
		t.Fatal("negative rid should not be treated as multiplexed")
	}

	// 3. Duplicate rid collision: superseding rid=42 must cancel prior worker WITHOUT emitting cancelled for rid=42.
	if err := client.sendFrame(ctx, []byte(`{"op":"slow","rid":42}`)); err != nil {
		t.Fatal(err)
	}
	<-firstStarted
	if err := client.sendFrame(ctx, []byte(`{"op":"fast","rid":42,"tag":"second"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-firstCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("superseded duplicate rid worker was not cancelled")
	}
	reply1, err := client.recvFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		OK  bool   `json:"ok"`
		Tag string `json:"tag"`
		RID int64  `json:"rid"`
	}
	if json.Unmarshal(reply1, &res) != nil || !res.OK || res.Tag != "second" || res.RID != 42 {
		t.Fatalf("expected only second rid=42 reply, got: %s", reply1)
	}
	// Follow with another request to confirm no stray cancelled reply for rid=42 was queued.
	if err := client.sendFrame(ctx, []byte(`{"op":"fast","rid":43,"tag":"after"}`)); err != nil {
		t.Fatal(err)
	}
	reply2, err := client.recvFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(reply2, &res) != nil || !res.OK || res.Tag != "after" || res.RID != 43 {
		t.Fatalf("unexpected stray frame before rid=43: %s", reply2)
	}
}

func TestRelaySmoothBackpressureDoesNotDisconnectBurst(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	relaySrv := httptest.NewServer(Relay())
	defer relaySrv.Close()
	endpoint := "ws" + strings.TrimPrefix(relaySrv.URL, "http")

	var key [32]byte
	rand.Read(key[:])
	deskCtx, stopDesk := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Run(deskCtx, endpoint, key, func(_ context.Context, plain []byte) []byte {
			return plain
		})
	}()
	defer func() { stopDesk(); <-done }()

	// Wait for desktop to join relay, then dial phone.
	var client *muxClient
	for ctx.Err() == nil {
		var challenge [32]byte
		rand.Read(challenge[:])
		room := hex.EncodeToString(derive(key, "edzet-v1-room", nil, nil))
		c, _, err := websocket.Dial(ctx, endpoint+"/v1/phone", &websocket.DialOptions{
			HTTPHeader: http.Header{roomHeader: {room}},
		})
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		c.SetReadLimit(32)
		if err := c.Write(ctx, websocket.MessageBinary, challenge[:]); err != nil {
			c.CloseNow()
			continue
		}
		_, desktop, err := c.Read(ctx)
		if err != nil || len(desktop) != 32 {
			c.CloseNow()
			time.Sleep(10 * time.Millisecond)
			continue
		}
		c.SetReadLimit(maxFrame)
		mk := func(label string) cipher.AEAD {
			block, _ := aes.NewCipher(derive(key, label, challenge[:], desktop))
			a, _ := cipher.NewGCM(block)
			return a
		}
		client = &muxClient{c: c, send: mk("edzet-v1-phone"), recv: mk("edzet-v1-desktop")}
		break
	}
	if client == nil {
		t.Fatal("failed to connect via relay")
	}
	defer client.c.CloseNow()

	// Send 140 rapid frames (> old hard-disconnect limit of 64/sec and > 128 burst)
	// and verify the relay paces smoothly instead of dropping the connection!
	const total = 140
	for i := range total {
		payload := []byte(`{"ok":true}`)
		if err := client.sendFrame(ctx, payload); err != nil {
			t.Fatalf("send %d failed (disconnected?): %v", i, err)
		}
		reply, err := client.recvFrame(ctx)
		if err != nil {
			t.Fatalf("recv %d failed (disconnected?): %v", i, err)
		}
		if !bytes.Equal(reply, payload) {
			t.Fatalf("mismatch at %d", i)
		}
	}
}
