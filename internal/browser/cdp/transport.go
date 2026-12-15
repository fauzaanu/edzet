package cdp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

const (
	// MaxFrameBytes is the upper bound for a single CDP frame payload (64 MiB).
	MaxFrameBytes int64 = 64 * 1024 * 1024

	defaultChannelBuffer = 256
)

var (
	// ErrNonLoopbackURL is returned when a WebSocket URL targets a non-loopback host.
	ErrNonLoopbackURL = errors.New("cdp: websocket endpoint must use a loopback host (127.0.0.1, [::1], or localhost)")
	// ErrInvalidWSURL is returned when a WebSocket URL is malformed or uses a disallowed scheme.
	ErrInvalidWSURL = errors.New("cdp: invalid websocket url")
	// ErrTransportClosed is returned when sending or receiving on a closed transport.
	ErrTransportClosed = errors.New("cdp: transport closed")
	// ErrFrameTooLarge is returned when a frame exceeds MaxFrameBytes.
	ErrFrameTooLarge = errors.New("cdp: frame exceeds 64 MiB limit")
)

// Transport abstracts the bidirectional JSON message channel for Chrome DevTools Protocol.
// Implementations include loopback WebSocket connections and in-process message bridges.
type Transport interface {
	Send(ctx context.Context, raw []byte) error
	Receive(ctx context.Context) ([]byte, error)
	Close() error
}

// ValidateLoopbackWSURL parses rawURL and verifies that it uses ws or wss and targets
// strictly a loopback host (127.0.0.1, [::1], or localhost).
func ValidateLoopbackWSURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: empty url", ErrInvalidWSURL)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWSURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "ws" && scheme != "wss" {
		return nil, fmt.Errorf("%w: unsupported scheme %q", ErrInvalidWSURL, u.Scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: credentials are not permitted in websocket url", ErrInvalidWSURL)
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("%w: missing host", ErrInvalidWSURL)
	}
	if !isStrictLoopbackHost(host) {
		return nil, fmt.Errorf("%w: got %q", ErrNonLoopbackURL, host)
	}
	return u, nil
}

func isStrictLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	return host == "127.0.0.1" || host == "::1"
}

type wsTransport struct {
	conn *websocket.Conn

	writeMu   sync.Mutex
	closeOnce sync.Once
	closed    chan struct{}
}

// DialWebSocket opens a pure-Go WebSocket transport to a loopback CDP endpoint.
// Non-loopback endpoints are rejected before any network dial occurs.
func DialWebSocket(ctx context.Context, wsURL string) (Transport, error) {
	u, err := ValidateLoopbackWSURL(wsURL)
	if err != nil {
		return nil, err
	}

	conn, _, err := websocket.Dial(ctx, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("cdp: dial websocket %s: %w", u.String(), err)
	}
	conn.SetReadLimit(MaxFrameBytes)

	return &wsTransport{
		conn:   conn,
		closed: make(chan struct{}),
	}, nil
}

func (t *wsTransport) Send(ctx context.Context, raw []byte) error {
	if int64(len(raw)) > MaxFrameBytes {
		return ErrFrameTooLarge
	}
	select {
	case <-t.closed:
		return ErrTransportClosed
	default:
	}

	t.writeMu.Lock()
	defer t.writeMu.Unlock()

	select {
	case <-t.closed:
		return ErrTransportClosed
	default:
	}

	if err := t.conn.Write(ctx, websocket.MessageText, raw); err != nil {
		select {
		case <-t.closed:
			return ErrTransportClosed
		default:
			return err
		}
	}
	return nil
}

func (t *wsTransport) Receive(ctx context.Context) ([]byte, error) {
	select {
	case <-t.closed:
		return nil, ErrTransportClosed
	default:
	}

	_, data, err := t.conn.Read(ctx)
	if err != nil {
		select {
		case <-t.closed:
			return nil, ErrTransportClosed
		default:
		}
		if errors.Is(err, io.EOF) || websocket.CloseStatus(err) != -1 {
			return nil, fmt.Errorf("%w: %v", ErrTransportClosed, err)
		}
		return nil, err
	}
	return data, nil
}

func (t *wsTransport) Close() error {
	var closeErr error
	t.closeOnce.Do(func() {
		close(t.closed)
		closeErr = t.conn.Close(websocket.StatusNormalClosure, "closed")
		if closeErr != nil && (errors.Is(closeErr, io.EOF) || websocket.CloseStatus(closeErr) != -1) {
			closeErr = nil
		}
	})
	return closeErr
}

type channelCloseState struct {
	once   sync.Once
	closed chan struct{}
}

func (s *channelCloseState) close() {
	s.once.Do(func() {
		close(s.closed)
	})
}

// ChannelTransport is an in-process Transport backed by Go channels.
// It bridges an embedded browser engine's DevTools message callbacks or an in-memory mock server.
type ChannelTransport struct {
	sendCh   chan []byte
	recvCh   chan []byte
	onSend   func(ctx context.Context, raw []byte) error
	state    *channelCloseState
	peerOnce sync.Once
	peer     *ChannelTransport
}

// NewChannelTransport returns an in-process bidirectional ChannelTransport.
// Callers on the host side can use Peer() for a mirrored Transport, or Deliver/ReadSent directly.
func NewChannelTransport() *ChannelTransport {
	c2h := make(chan []byte, defaultChannelBuffer)
	h2c := make(chan []byte, defaultChannelBuffer)
	state := &channelCloseState{closed: make(chan struct{})}

	return &ChannelTransport{
		sendCh: c2h,
		recvCh: h2c,
		state:  state,
	}
}

// NewCallbackChannelTransport creates a ChannelTransport where Send forwards bytes directly
// to onSend (for example, an embedded DevTools host callback) while incoming messages are
// pushed via Deliver.
func NewCallbackChannelTransport(onSend func(ctx context.Context, raw []byte) error) *ChannelTransport {
	t := NewChannelTransport()
	t.onSend = onSend
	return t
}

// Peer returns the mirrored Transport endpoint connected to this ChannelTransport.
// Messages sent on t are received by t.Peer(), and vice versa. Closing either side closes both.
func (t *ChannelTransport) Peer() *ChannelTransport {
	t.peerOnce.Do(func() {
		t.peer = &ChannelTransport{
			sendCh: t.recvCh,
			recvCh: t.sendCh,
			state:  t.state,
		}
	})
	return t.peer
}

// Send writes a copy of raw to the remote side of the channel transport.
func (t *ChannelTransport) Send(ctx context.Context, raw []byte) error {
	if int64(len(raw)) > MaxFrameBytes {
		return ErrFrameTooLarge
	}
	select {
	case <-t.state.closed:
		return ErrTransportClosed
	default:
	}

	cp := append([]byte(nil), raw...)
	if t.onSend != nil {
		return t.onSend(ctx, cp)
	}

	select {
	case <-t.state.closed:
		return ErrTransportClosed
	case <-ctx.Done():
		return ctx.Err()
	case t.sendCh <- cp:
		return nil
	}
}

// Receive blocks until the next inbound message is delivered, ctx is cancelled, or the transport closes.
func (t *ChannelTransport) Receive(ctx context.Context) ([]byte, error) {
	select {
	case <-t.state.closed:
		return nil, ErrTransportClosed
	default:
	}

	select {
	case <-t.state.closed:
		return nil, ErrTransportClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	case msg := <-t.recvCh:
		return msg, nil
	}
}

// Deliver pushes an inbound CDP message from the host side into Receive.
func (t *ChannelTransport) Deliver(ctx context.Context, raw []byte) error {
	if int64(len(raw)) > MaxFrameBytes {
		return ErrFrameTooLarge
	}
	select {
	case <-t.state.closed:
		return ErrTransportClosed
	default:
	}

	cp := append([]byte(nil), raw...)
	select {
	case <-t.state.closed:
		return ErrTransportClosed
	case <-ctx.Done():
		return ctx.Err()
	case t.recvCh <- cp:
		return nil
	}
}

// ReadSent reads the next outbound message written by Send.
func (t *ChannelTransport) ReadSent(ctx context.Context) ([]byte, error) {
	select {
	case <-t.state.closed:
		return nil, ErrTransportClosed
	default:
	}

	select {
	case <-t.state.closed:
		return nil, ErrTransportClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	case msg := <-t.sendCh:
		return msg, nil
	}
}

// Close closes both ends of the channel transport and unblocks pending Send/Receive calls.
func (t *ChannelTransport) Close() error {
	t.state.close()
	return nil
}
