package transport

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"
)

const (
	// FrameJSON is the legacy uncompressed UTF-8 JSON envelope ('{').
	FrameJSON byte = '{'
	// FrameGzipJSON carries [0x01][gzip(jsonBytes)].
	FrameGzipJSON byte = 0x01
	// FrameBinary carries [0x02][hdrLen: uint32 BE][hdrJsonBytes][rawBinaryBytes].
	FrameBinary byte = 0x02
	// FrameGzipBinary carries [0x03][hdrLen: uint32 BE][hdrJsonBytes][gzip(rawBinaryBytes)].
	FrameGzipBinary byte = 0x03

	// GzipThreshold is the minimum payload size for gzip compression.
	GzipThreshold = 512
	// MaxJSONRequest caps JSON-only inbound commands.
	MaxJSONRequest = 64 << 10
	// MaxBinaryRequest caps inbound binary frames (e.g. chatUpload).
	MaxBinaryRequest = 512 << 10
	// MaxFramePayload caps any decrypted frame payload (1 MiB).
	MaxFramePayload = maxPayload
)

type peerCtxKey struct{}
type pushCtxKey struct{}

// withPeerContext attaches the stable connection-level peer context to a
// per-request cancellable context so handlers can check peer identity while
// honoring per-request cancellation.
func withPeerContext(reqCtx, connCtx context.Context) context.Context {
	if reqCtx == connCtx {
		return reqCtx
	}
	return context.WithValue(reqCtx, peerCtxKey{}, connCtx)
}

// PeerContext returns the underlying connection-level peer context if ctx is a
// multiplexed per-request context, or ctx itself otherwise.
func PeerContext(ctx context.Context) context.Context {
	if ctx == nil {
		return nil
	}
	if peer, ok := ctx.Value(peerCtxKey{}).(context.Context); ok && peer != nil {
		return peer
	}
	return ctx
}

func withPushSender(ctx context.Context, fn func([]byte) bool) context.Context {
	if ctx == nil || fn == nil {
		return ctx
	}
	return context.WithValue(ctx, pushCtxKey{}, fn)
}

// Push enqueues a server-initiated frame on the peer's encrypted WebSocket
// stream without blocking. Returns false if the peer has no push sink, is
// closed, or its outbound push queue is full.
func Push(peerCtx context.Context, frame []byte) bool {
	peer := PeerContext(peerCtx)
	if peer == nil || len(frame) == 0 || len(frame) > MaxFramePayload {
		return false
	}
	fn, ok := peer.Value(pushCtxKey{}).(func([]byte) bool)
	if !ok || fn == nil {
		return false
	}
	return fn(frame)
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return w
	},
}

func gzipBytes(src []byte) ([]byte, error) {
	var buf bytes.Buffer
	buf.Grow(min(len(src), 64<<10))
	w := gzipWriterPool.Get().(*gzip.Writer)
	w.Reset(&buf)
	defer func() {
		w.Reset(io.Discard)
		gzipWriterPool.Put(w)
	}()
	if _, err := w.Write(src); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func gunzipBytes(src []byte, limit int) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(out) > limit {
		return nil, errors.New("compressed payload exceeds limit")
	}
	return out, nil
}

// UnpackFrame decodes any v1/v2 plaintext envelope into its JSON header and
// optional binary attachment, enforcing maxDecoded on decompressed sizes.
func UnpackFrame(frame []byte, maxDecoded int) (headerJSON, binaryData []byte, kind byte, err error) {
	if len(frame) == 0 {
		return nil, nil, 0, errors.New("empty frame")
	}
	kind = frame[0]
	switch kind {
	case FrameJSON:
		if len(frame) > maxDecoded {
			return nil, nil, kind, errors.New("frame exceeds limit")
		}
		return frame, nil, kind, nil
	case FrameGzipJSON:
		out, err := gunzipBytes(frame[1:], maxDecoded)
		if err != nil {
			return nil, nil, kind, err
		}
		return out, nil, kind, nil
	case FrameBinary:
		if len(frame) < 5 {
			return nil, nil, kind, errors.New("truncated binary header")
		}
		hdrLen := binary.BigEndian.Uint32(frame[1:5])
		if hdrLen == 0 || int(hdrLen) > MaxJSONRequest || 5+int(hdrLen) > len(frame) {
			return nil, nil, kind, errors.New("invalid binary header length")
		}
		bin := frame[5+hdrLen:]
		if len(bin) > maxDecoded {
			return nil, nil, kind, errors.New("binary payload exceeds limit")
		}
		return frame[5 : 5+hdrLen], bin, kind, nil
	case FrameGzipBinary:
		if len(frame) < 5 {
			return nil, nil, kind, errors.New("truncated binary header")
		}
		hdrLen := binary.BigEndian.Uint32(frame[1:5])
		if hdrLen == 0 || int(hdrLen) > MaxJSONRequest || 5+int(hdrLen) > len(frame) {
			return nil, nil, kind, errors.New("invalid binary header length")
		}
		bin, err := gunzipBytes(frame[5+hdrLen:], maxDecoded)
		if err != nil {
			return nil, nil, kind, err
		}
		return frame[5 : 5+hdrLen], bin, kind, nil
	default:
		return nil, nil, kind, errors.New("unknown frame type")
	}
}

// PackJSON optionally compresses a UTF-8 JSON object with 0x01 when allowGzip
// is true, payload >= GzipThreshold, and the compressed output is smaller.
func PackJSON(jsonBytes []byte, allowGzip bool) []byte {
	if !allowGzip || len(jsonBytes) < GzipThreshold {
		return jsonBytes
	}
	gz, err := gzipBytes(jsonBytes)
	if err != nil || 1+len(gz) >= len(jsonBytes) || 1+len(gz) > MaxFramePayload {
		return jsonBytes
	}
	out := make([]byte, 1+len(gz))
	out[0] = FrameGzipJSON
	copy(out[1:], gz)
	return out
}

// PackBinary builds a 0x02 (or 0x03 if allowGzip shrinks the binary payload)
// frame. Returns (nil, false) if the resulting frame exceeds MaxFramePayload.
func PackBinary(hdrJSON, bin []byte, allowGzip bool) ([]byte, bool) {
	if len(hdrJSON) == 0 || len(hdrJSON) > MaxJSONRequest {
		return nil, false
	}
	if allowGzip && len(bin) >= GzipThreshold {
		if gz, err := gzipBytes(bin); err == nil && len(gz) < len(bin) && 5+len(hdrJSON)+len(gz) <= MaxFramePayload {
			out := make([]byte, 5+len(hdrJSON)+len(gz))
			out[0] = FrameGzipBinary
			binary.BigEndian.PutUint32(out[1:5], uint32(len(hdrJSON)))
			copy(out[5:], hdrJSON)
			copy(out[5+len(hdrJSON):], gz)
			return out, true
		}
	}
	if 5+len(hdrJSON)+len(bin) > MaxFramePayload {
		return nil, false
	}
	out := make([]byte, 5+len(hdrJSON)+len(bin))
	out[0] = FrameBinary
	binary.BigEndian.PutUint32(out[1:5], uint32(len(hdrJSON)))
	copy(out[5:], hdrJSON)
	copy(out[5+len(hdrJSON):], bin)
	return out, true
}

// InjectRIDJSON ensures a UTF-8 JSON object contains "rid":<rid>.
func InjectRIDJSON(jsonBytes []byte, rid int64) []byte {
	trimmed := bytes.TrimSpace(jsonBytes)
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return jsonBytes
	}
	if jsonHasRID(trimmed) {
		return jsonBytes
	}
	var out []byte
	out = make([]byte, 0, len(trimmed)+24)
	out = append(out, trimmed[:len(trimmed)-1]...)
	if len(bytes.TrimSpace(trimmed[1:len(trimmed)-1])) > 0 {
		out = append(out, ',')
	}
	out = append(out, `"rid":`...)
	out = strconv.AppendInt(out, rid, 10)
	out = append(out, '}')
	return out
}

func jsonHasRID(data []byte) bool {
	if !bytes.Contains(data, []byte(`"rid"`)) {
		return false
	}
	var probe struct {
		RID *int64 `json:"rid"`
	}
	return json.Unmarshal(data, &probe) == nil && probe.RID != nil
}

// EnsureRID ensures a reply frame carries "rid":<rid> in its JSON body or
// binary header. For 0x01 frames it checks/re-packs only if needed.
func EnsureRID(frame []byte, rid int64) []byte {
	if len(frame) == 0 {
		return frame
	}
	switch frame[0] {
	case FrameJSON:
		return InjectRIDJSON(frame, rid)
	case FrameBinary, FrameGzipBinary:
		if len(frame) < 5 {
			return frame
		}
		hdrLen := int(binary.BigEndian.Uint32(frame[1:5]))
		if hdrLen <= 0 || 5+hdrLen > len(frame) {
			return frame
		}
		hdr := frame[5 : 5+hdrLen]
		if jsonHasRID(hdr) {
			return frame
		}
		newHdr := InjectRIDJSON(hdr, rid)
		payload := frame[5+hdrLen:]
		if 5+len(newHdr)+len(payload) > MaxFramePayload {
			return frame
		}
		out := make([]byte, 5+len(newHdr)+len(payload))
		out[0] = frame[0]
		binary.BigEndian.PutUint32(out[1:5], uint32(len(newHdr)))
		copy(out[5:], newHdr)
		copy(out[5+len(newHdr):], payload)
		return out
	case FrameGzipJSON:
		raw, _, _, err := UnpackFrame(frame, (8<<20)+1024)
		if err != nil || jsonHasRID(raw) {
			return frame
		}
		raw = InjectRIDJSON(raw, rid)
		packed := PackJSON(raw, true)
		if len(packed) > MaxFramePayload {
			return frame
		}
		return packed
	default:
		return frame
	}
}

type requestMeta struct {
	Op        string `json:"op"`
	RID       *int64 `json:"rid"`
	TargetRID *int64 `json:"targetRid"`
}

func peekRequestMeta(plain []byte) (op string, rid, targetRid int64, hasRID bool) {
	hdr, _, _, err := UnpackFrame(plain, MaxBinaryRequest)
	if err != nil {
		return "", 0, 0, false
	}
	var meta requestMeta
	if json.Unmarshal(hdr, &meta) != nil || meta.RID == nil || *meta.RID <= 0 {
		return "", 0, 0, false
	}
	rid = *meta.RID
	targetRid = rid
	if meta.TargetRID != nil && *meta.TargetRID > 0 {
		targetRid = *meta.TargetRID
	}
	return meta.Op, rid, targetRid, true
}
