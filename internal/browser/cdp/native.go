package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

// NativeCall starts a DevTools operation on an embedded page. The native
// browser delivers the result asynchronously, without a debugging socket.
type NativeCall func(ctx context.Context, sessionID, method, params string, reply func(result string, err error)) error

type NativeTransport struct {
	*ChannelTransport
	release func() error
}

func NewNativeTransport(call NativeCall, release func() error) *NativeTransport {
	t := &NativeTransport{release: sync.OnceValue(release)}
	t.ChannelTransport = NewCallbackChannelTransport(func(ctx context.Context, raw []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var req rpcEnvelope
		if err := json.Unmarshal(raw, &req); err != nil {
			return err
		}
		if req.ID == nil || req.Method == "" {
			return errors.New("cdp: invalid native request")
		}
		if len(req.Params) == 0 {
			req.Params = json.RawMessage("{}")
		}
		id := req.ID
		return call(ctx, req.SessionID, req.Method, string(req.Params), func(result string, err error) {
			reply := rpcEnvelope{ID: id}
			if err != nil || !json.Valid([]byte(result)) {
				reply.Error = &ProtocolError{Code: -32000, Message: "native DevTools call failed"}
			} else {
				reply.Result = json.RawMessage(result)
			}
			t.enqueue(reply)
		})
	})
	return t
}

// Event delivers one native protocol event to the page session.
func (t *NativeTransport) Event(sessionID, method, params string) {
	t.enqueue(rpcEnvelope{SessionID: sessionID, Method: method, Params: json.RawMessage(params)})
}

// Never block an engine callback or silently lose events (including navigation
// invalidations). On overflow, the client's read loop releases subscriptions
// and the next call opens a fresh session.
func (t *NativeTransport) enqueue(message rpcEnvelope) {
	raw, err := json.Marshal(message)
	if err == nil && int64(len(raw)) <= MaxFrameBytes {
		select {
		case <-t.state.closed:
			return
		case t.recvCh <- raw:
			return
		default:
		}
	}
	t.state.close()
}

func (t *NativeTransport) Close() error {
	t.state.close()
	return t.release()
}
