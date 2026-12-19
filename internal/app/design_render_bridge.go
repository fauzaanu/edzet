package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/vault"
	"github.com/google/uuid"
)

const DesignRenderEvent = "design:render"

type DesignRenderNotice struct {
	CallID string `json:"callId"`
}

type designRenderRequest struct {
	Scene       design.Scene `json:"scene"`
	Format      string       `json:"format"`
	Scale       int          `json:"scale"`
	Transparent bool         `json:"transparent"`
	Zones       bool         `json:"zones"`
	MediaID     string       `json:"mediaId,omitempty"`
	MaxSide     int          `json:"maxSide,omitempty"`
}

type renderReply struct {
	data []byte
	err  error
}

type renderCall struct {
	id, request, mime, mediaID string
	disk                       *vault.Disk
	assets                     []string
	reply                      chan renderReply
}

// DesignRenderBridge publishes only a wake-up. The gated service owns the
// single-use request and reply. A cancelled call cannot satisfy its successor.
type DesignRenderBridge struct {
	notify func(DesignRenderNotice)
	slot   chan struct{}
	mu     sync.Mutex
	active *renderCall
}

func NewDesignRenderBridge(notify func(DesignRenderNotice)) *DesignRenderBridge {
	return &DesignRenderBridge{notify: notify, slot: make(chan struct{}, 1)}
}

func (w *Workspace) SetDesignRenderer(b *DesignRenderBridge) { w.designRenderer = b }

func (w *Workspace) DesignRenderer() *DesignRenderBridge { return w.designRenderer }

var errWebPUnavailable = errors.New("WebP encoder unavailable")
var expiredRender = &model.Error{Code: model.ErrNotFound, Message: "Design render request expired"}

func (b *DesignRenderBridge) render(ctx context.Context, req designRenderRequest, disk *vault.Disk) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 28*time.Second)
	defer cancel()
	select {
	case b.slot <- struct{}{}:
		defer func() { <-b.slot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if disk != nil {
		// The public wake-up ID never authorizes media reads.
		req.MediaID = uuid.NewString()
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	call := &renderCall{id: uuid.NewString(), request: string(body), mime: "image/" + req.Format, disk: disk, mediaID: req.MediaID, assets: req.Scene.AssetPaths(), reply: make(chan renderReply, 1)}
	b.mu.Lock()
	b.active = call
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.active = nil; b.mu.Unlock() }()
	b.notify(DesignRenderNotice{call.id})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-call.reply:
		return r.data, r.err
	}
}

func (b *DesignRenderBridge) Take(id string) (string, error) {
	if b == nil {
		return "", expiredRender
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.active
	if c == nil || c.id != id || c.request == "" {
		return "", expiredRender
	}
	req := c.request
	c.request = ""
	return req, nil
}

func (b *DesignRenderBridge) Resolve(id, encoded, mime, failure string) error {
	if b == nil {
		return expiredRender
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.active
	if c == nil || c.id != id || c.request != "" {
		return expiredRender
	}
	var r renderReply
	switch {
	case failure == "webp-unavailable" && c.mime == "image/webp":
		r.err = errWebPUnavailable
	case failure != "":
		r.err = invalid("Design render failed: %.300s", failure)
	case mime != c.mime || len(encoded) > base64.StdEncoding.EncodedLen(canvas.MaxExportImageBytes):
		r.err = invalid("Invalid design image type or size")
	default:
		data, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil || len(data) > canvas.MaxExportImageBytes || http.DetectContentType(data) != mime {
			r.err = invalid("Invalid design image")
		} else {
			r.data = data
		}
	}
	c.reply <- r
	b.active = nil
	if failure == "" {
		return r.err
	}
	return nil
}

// Bind render loads to the document vault even when the user switches folders.
// An expired request must never fall through to the active vault.
func (b *DesignRenderBridge) MediaMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, vault.MediaPrefix)
		if !ok || !r.URL.Query().Has("designRender") {
			next.ServeHTTP(w, r)
			return
		}
		b.mu.Lock()
		call := b.active
		if call == nil || call.request != "" || call.disk == nil || call.mediaID != r.URL.Query().Get("designRender") || !slices.Contains(call.assets, name) {
			b.mu.Unlock()
			http.NotFound(w, r)
			return
		}
		path := call.disk.Path
		b.mu.Unlock()
		vault.MediaMiddleware(func() (*vault.Disk, error) { return vault.Open(path) }, http.NotFoundHandler()).ServeHTTP(w, r)
	})
}
