package remote

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"testing"

	"edzet/internal/browser"
	"edzet/internal/model"
)

type testDisplay struct {
	tab              browser.TabState
	frame            browser.RemoteViewport
	captures, inputs int
	action           string
	x, y, dy         float64
	onCapture        func()
}

func (b *testDisplay) ActiveTabID() string { return b.tab.ID }
func (b *testDisplay) GetTab(id string) (browser.TabState, error) {
	if id != b.tab.ID {
		return browser.TabState{}, errors.New("wrong tab")
	}
	return b.tab, nil
}
func (b *testDisplay) RemoteFrame(_ context.Context, doc string) (browser.RemoteViewport, error) {
	b.captures++
	if doc != b.tab.DocumentID {
		return browser.RemoteViewport{}, errors.New("wrong file")
	}
	b.frame.TabID, b.frame.Epoch = b.tab.ID, b.tab.Epoch
	if b.onCapture != nil {
		b.onCapture()
	}
	return b.frame, nil
}
func (b *testDisplay) RemoteInput(_ context.Context, doc string, tab browser.TabState, action string, x, y, dx, dy float64) error {
	b.inputs++
	if doc != b.tab.DocumentID || tab.ID != b.tab.ID || tab.Epoch != b.tab.Epoch || dx != 0 {
		return errors.New("wrong target")
	}
	b.action, b.x, b.y, b.dy = action, x, y, dy
	if action == "reload" || action == "back" || action == "forward" {
		b.tab.Epoch++
	}
	return nil
}

func TestBrowserDisplay(t *testing.T) {
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID
	doc := create(t, w, p, model.DocumentBrowser, "")
	note := create(t, w, p, model.DocumentNote, "")
	var pixels bytes.Buffer
	if err := jpeg.Encode(&pixels, image.NewGray(image.Rect(0, 0, 12, 8)), nil); err != nil {
		t.Fatal(err)
	}
	b := &testDisplay{frame: browser.RemoteViewport{JPEG: pixels.Bytes(), Width: 12, Height: 8}}
	tab := browser.TabState{ProjectID: p, DocumentID: doc.ID, Active: true, Visible: true, ID: "tab", Epoch: 1, Title: "private title", URL: "https://example.invalid/"}
	blocked := true
	opens := 0
	s, err := NewSession(ctx, w, f.Path, func(_ context.Context, project, id string) error {
		opens++
		if blocked || project != p || id != doc.ID {
			return errors.New("draft")
		}
		b.tab = tab
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.browser = b
	call := func(peer context.Context, project, id, kind, value, want string) {
		t.Helper()
		raw := s.Handle(peer, encode(map[string]string{"op": "browser", "projectId": project, "documentId": id, "kind": kind, "value": value}))
		if want != "" {
			if !bytes.Equal(raw, failure(want)) {
				t.Fatalf("%s: expected %s, got %d bytes: %.60s", kind, want, len(raw), raw)
			}
			return
		}
		expected := encode(map[string]any{"ok": true, "format": "browser", "width": 12, "height": 8, "image": pixels.Bytes()})
		if !bytes.Equal(raw, expected) || len(raw) >= 1<<20 {
			t.Fatalf("%s: unexpected frame or leaked metadata", kind)
		}
	}
	request := func(kind, value, want string) { t.Helper(); call(ctx, p, doc.ID, kind, value, want) }
	call(ctx, "other", doc.ID, "open", "", "denied")
	call(ctx, p, note.ID, "open", "", "denied")
	request("open", "url", "invalid")
	request("open", "", "blocked")
	if opens != 1 || b.captures != 0 {
		t.Fatal("unapproved navigation")
	}
	request("frame", "", "no_page")
	blocked = false
	request("open", "", "")
	request("tap", "0.25,0.75", "")
	if b.action != "click" || b.x != 0.25 || b.y != 0.75 {
		t.Fatal("tap")
	}
	request("scroll", "-140", "")
	if b.action != "scroll" || b.dy != -140 {
		t.Fatal("scroll")
	}
	for _, kind := range []string{"reload", "back", "forward"} {
		request(kind, "", "")
		if b.action != kind {
			t.Fatal(kind)
		}
	}
	for _, v := range []string{"NaN,0", "-0.1,0", "0,1.1", "0,0,0", "1,", "0,+Inf"} {
		request("tap", v, "invalid")
	}
	for _, v := range []string{"NaN", "-Inf", "4097", "0", ""} {
		request("scroll", v, "invalid")
	}
	request("type", "text", "invalid")
	other, cancel := context.WithCancel(ctx)
	defer cancel()
	call(other, p, doc.ID, "tap", "0,0", "stale")
	b.tab.Epoch++
	request("tap", "0,0", "stale")
	b.tab.ID = "other"
	request("reload", "", "stale")
	if opens != 2 || b.inputs != 5 || b.captures != 6 {
		t.Fatal("unexpected browser access")
	}
	b.tab.ProjectID = "other"
	request("frame", "", "denied")
	b.tab = tab
	b.tab.DocumentID = "other"
	request("frame", "", "denied")
	b.tab = tab
	b.tab.Visible = false
	request("frame", "", "no_page")
	if b.captures != 6 {
		t.Fatal("captured hidden or unrelated tab")
	}
	b.tab = tab
	b.onCapture = func() { b.tab.Epoch++ }
	request("frame", "", "stale")
	b.onCapture = func() { b.tab.ID = "replacement" }
	request("frame", "", "stale")
	b.onCapture = func() { b.frame.TabID = "other" }
	request("frame", "", "stale")
	b.onCapture = nil
	b.tab = tab
	b.frame.JPEG = nil
	request("frame", "", "no_page")
	b.frame.JPEG = []byte("invalid")
	request("frame", "", "unavailable")
	b.frame.JPEG = make([]byte, 800000)
	request("frame", "", "too_large")
	b.frame.JPEG = pixels.Bytes()
	b.onCapture = func() { openFolder(t, w) }
	request("frame", "", "denied")
	request("open", "", "denied")
}

func BenchmarkBrowserFrameEncoding(b *testing.B) {
	frame := browser.RemoteViewport{JPEG: make([]byte, 256<<10), Width: 1280, Height: 720}
	b.ReportAllocs()
	b.SetBytes(int64(len(frame.JPEG)))
	for b.Loop() {
		encodeBrowserFrame(frame)
	}
}
