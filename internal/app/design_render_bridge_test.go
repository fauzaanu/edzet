package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"edzet/internal/design"
)

func TestDesignRenderBridgeLifecycle(t *testing.T) {
	t.Parallel()
	calls := make(chan DesignRenderNotice, 2)
	b := NewDesignRenderBridge(func(n DesignRenderNotice) { calls <- n })
	req := designRenderRequest{Scene: design.NewScene("ig-square", 0, 0), Format: "png", Scale: 1}
	run := func(ctx context.Context) <-chan error {
		done := make(chan error, 1)
		go func() { _, err := b.render(ctx, req, nil); done <- err }()
		return done
	}
	ctx, cancel := context.WithCancel(t.Context())
	first := run(ctx)
	id := (<-calls).CallID
	if err := b.Resolve(id, "", "", "bad"); err == nil {
		t.Fatal("resolved before take")
	}
	if _, err := b.Take(id); err != nil {
		t.Fatal(err)
	}
	second := run(t.Context())
	cancel()
	if !errors.Is(<-first, context.Canceled) {
		t.Fatal("did not cancel")
	}
	next := (<-calls).CallID
	if err := b.Resolve(id, "", "", "expired"); err == nil {
		t.Fatal("accepted stale response")
	}
	if _, err := b.Take(next); err != nil {
		t.Fatal(err)
	}
	if err := b.Resolve(next, base64.StdEncoding.EncodeToString([]byte("not an image")), "image/png", ""); err == nil {
		t.Fatal("accepted spoofed image")
	}
	if err := <-second; err == nil {
		t.Fatal("caller did not receive failure")
	}
	req.Format = "webp"
	third := run(t.Context())
	next = (<-calls).CallID
	if _, err := b.Take(next); err != nil {
		t.Fatal(err)
	}
	if err := b.Resolve(next, "", "image/webp", "webp-unavailable"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(<-third, errWebPUnavailable) {
		t.Fatal("missing fallback signal")
	}
}

func TestDesignRenderMediaIsScoped(t *testing.T) {
	t.Parallel()
	w, _, project, _ := canvasTestWorkspace(t)
	const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jLNsAAAAASUVORK5CYII="
	path, err := w.ImportMediaBytes("art.png", pixel)
	if err != nil {
		t.Fatal(err)
	}
	other, err := w.ImportMediaBytes("other.png", pixel)
	if err != nil {
		t.Fatal(err)
	}
	scene := design.NewScene("custom", 10, 10)
	scene.Layers = []design.Layer{{ID: "shape", Kind: "rect", Width: 10, Height: 10, Mask: &design.Mask{Kind: "alpha", MaskSrc: path}}}
	var b *DesignRenderBridge
	var id string
	status := func(name string) int {
		response := httptest.NewRecorder()
		b.MediaMiddleware(http.NotFoundHandler()).ServeHTTP(response, httptest.NewRequest("GET", "/edzet-media/"+name+"?designRender="+id, nil))
		return response.Code
	}
	b = NewDesignRenderBridge(func(n DesignRenderNotice) {
		body, _ := json.Marshal(n)
		if string(body) != `{"callId":"`+n.CallID+`"}` {
			t.Fatal("broadcast included private data")
		}
		id = n.CallID
		raw, err := b.Take(id)
		var request designRenderRequest
		if err != nil || json.Unmarshal([]byte(raw), &request) != nil || request.MediaID == "" || status(path) != 404 {
			t.Fatal("public event authorized a media read")
		}
		id = request.MediaID
		if status(path) != 200 || status(other) != 404 {
			t.Fatal("wrong media scope")
		}
		if err := b.Resolve(n.CallID, pixel, "image/png", ""); err != nil {
			t.Fatal(err)
		}
	})
	w.SetDesignRenderer(b)
	if _, err := w.PreviewDesign(t.Context(), DesignDocument{Scene: scene, ProjectID: project}, false); err != nil {
		t.Fatal(err)
	}
	if status(path) != 404 {
		t.Fatal("expired render served a mask")
	}
}
