package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"sync"
	"testing"
	"time"

	"edzet/internal/browser"
	"edzet/internal/model"
	"edzet/internal/remote/transport"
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
	t.Parallel()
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
	s, err := NewSession(w, func(_ context.Context, project, id string) error {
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

type testDisplayV2 struct {
	testDisplay
	mu            sync.Mutex
	lastOpts      browser.CaptureOptions
	viewportCalls []browser.RemoteViewportOverride
	clearedTabs   []string
	keyText       string
	keyName       string
	dx            float64
}

func (b *testDisplayV2) RemoteFrameWithOptions(_ context.Context, doc string, opts browser.CaptureOptions) (browser.RemoteViewport, error) {
	b.mu.Lock()
	b.lastOpts = opts
	b.mu.Unlock()
	f, err := b.RemoteFrame(context.Background(), doc)
	if err != nil {
		return f, err
	}
	f.Data = f.JPEG
	f.Format = "jpeg"
	f.CSSWidth, f.CSSHeight = 390, 844
	f.CanBack, f.CanForward = b.tab.CanGoBack, b.tab.CanGoForward
	return f, nil
}

func (b *testDisplayV2) RemoteInput(_ context.Context, doc string, tab browser.TabState, action string, x, y, dx, dy float64) error {
	b.inputs++
	if doc != b.tab.DocumentID || tab.ID != b.tab.ID || tab.Epoch != b.tab.Epoch {
		return errors.New("wrong target")
	}
	b.action, b.x, b.y, b.dx, b.dy = action, x, y, dx, dy
	return nil
}

func (b *testDisplayV2) RemoteViewportSet(_ context.Context, doc string, tab browser.TabState, ov browser.RemoteViewportOverride) error {
	if doc != b.tab.DocumentID || tab.ID != b.tab.ID || tab.Epoch != b.tab.Epoch {
		return errors.New("wrong target")
	}
	b.mu.Lock()
	b.viewportCalls = append(b.viewportCalls, ov)
	b.mu.Unlock()
	return nil
}

func (b *testDisplayV2) RemoteViewportClear(_ context.Context, tabID string) error {
	b.mu.Lock()
	b.clearedTabs = append(b.clearedTabs, tabID)
	b.mu.Unlock()
	return nil
}

func (b *testDisplayV2) RemoteKeyInput(_ context.Context, doc string, tab browser.TabState, text, key string) error {
	if doc != b.tab.DocumentID || tab.ID != b.tab.ID || tab.Epoch != b.tab.Epoch {
		return errors.New("wrong target")
	}
	b.keyText, b.keyName = text, key
	return nil
}

func TestBrowserDisplayV2Features(t *testing.T) {
	t.Parallel()
	peer, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID
	doc := create(t, w, p, model.DocumentBrowser, "")

	var pixels bytes.Buffer
	if err := jpeg.Encode(&pixels, image.NewGray(image.Rect(0, 0, 20, 10)), nil); err != nil {
		t.Fatal(err)
	}
	disp := &testDisplayV2{
		testDisplay: testDisplay{
			tab:   browser.TabState{ProjectID: p, DocumentID: doc.ID, Active: true, Visible: true, ID: "tab-v2", Epoch: 1, CanGoBack: true},
			frame: browser.RemoteViewport{JPEG: pixels.Bytes(), Width: 20, Height: 10},
		},
	}
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.browser = disp
	s.setCaps(peer, []string{"bin", "gzip", "browser_v2"})

	// 1. Binary 0x02 frame delivery with cssWidth, cssHeight, hash, epoch, canBack.
	raw := s.Handle(peer, encode(command{
		request:  request{Op: "browser", ProjectID: p, DocumentID: doc.ID},
		Kind:     "frame",
		Format:   "webp",
		Quality:  70,
		MaxWidth: 780,
	}))
	hdr, imgBin, kind, err := transport.UnpackFrame(raw, transport.MaxFramePayload)
	if err != nil || kind != transport.FrameBinary || !bytes.Equal(imgBin, pixels.Bytes()) {
		t.Fatalf("expected 0x02 browser frame, err=%v kind=0x%x", err, kind)
	}
	var meta struct {
		OK         bool   `json:"ok"`
		Format     string `json:"format"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		CSSWidth   int    `json:"cssWidth"`
		CSSHeight  int    `json:"cssHeight"`
		Epoch      uint64 `json:"epoch"`
		Hash       string `json:"hash"`
		CanBack    bool   `json:"canBack"`
		CanForward bool   `json:"canForward"`
	}
	if json.Unmarshal(hdr, &meta) != nil || !meta.OK || meta.CSSWidth != 390 || meta.CSSHeight != 844 || meta.Hash == "" || !meta.CanBack || meta.Epoch != 1 {
		t.Fatalf("unexpected browser_v2 meta: %s", hdr)
	}

	// 2. Dirty-frame hash returns unchanged:true.
	uncRaw := s.Handle(peer, encode(command{
		request:  request{Op: "browser", ProjectID: p, DocumentID: doc.ID},
		Kind:     "frame",
		LastHash: meta.Hash,
	}))
	var unc struct {
		OK        bool   `json:"ok"`
		Unchanged bool   `json:"unchanged"`
		Hash      string `json:"hash"`
		Epoch     uint64 `json:"epoch"`
	}
	if json.Unmarshal(uncRaw, &unc) != nil || !unc.OK || !unc.Unchanged || unc.Hash != meta.Hash || unc.Epoch != 1 {
		t.Fatalf("expected unchanged frame: %s", uncRaw)
	}

	// 3. Graceful epoch recovery on frame poll when epoch advances mid-capture!
	bumped := false
	disp.onCapture = func() {
		if !bumped {
			bumped = true
			disp.tab.Epoch = 2
		}
	}
	recovered := s.Handle(peer, encode(command{
		request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID},
		Kind:    "frame",
	}))
	recHdr, _, recKind, err := transport.UnpackFrame(recovered, transport.MaxFramePayload)
	if err != nil || recKind != transport.FrameBinary || !bytes.Contains(recHdr, []byte(`"epoch":2`)) {
		t.Fatalf("expected graceful epoch recovery to epoch 2, err=%v kind=0x%x hdr=%s", err, recKind, recHdr)
	}
	disp.onCapture = nil

	// 4. Targeted 2D scroll with x, y, dx, dy.
	sx, sy, sdx, sdy := 0.3, 0.7, 45.0, -220.0
	scrRaw := s.Handle(peer, encode(command{
		request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID},
		Kind:    "scroll",
		X:       &sx,
		Y:       &sy,
		DX:      &sdx,
		DY:      &sdy,
	}))
	if _, _, _, err := transport.UnpackFrame(scrRaw, transport.MaxFramePayload); err != nil {
		t.Fatalf("2D scroll failed: %v", err)
	}
	if disp.action != "scroll" || disp.x != 0.3 || disp.y != 0.7 || disp.dx != 45 || disp.dy != -220 {
		t.Fatalf("wrong 2D scroll args: %s (%v,%v) (%v,%v)", disp.action, disp.x, disp.y, disp.dx, disp.dy)
	}

	// 5. Safe keyboard/text input allowlist (and kind:"type" stays rejected!).
	if !bytes.Equal(s.Handle(peer, encode(command{request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID}, Kind: "type", Value: "hi"})), failure("invalid")) {
		t.Fatal("kind=type must remain rejected")
	}
	if !bytes.Equal(s.Handle(peer, encode(command{request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID}, Kind: "input", Key: "F12"})), failure("invalid")) {
		t.Fatal("non-allowlisted key accepted")
	}
	if !bytes.Equal(s.Handle(peer, encode(command{request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID}, Kind: "input", Text: "bad\x00ctrl"})), failure("invalid")) {
		t.Fatal("control character text accepted")
	}
	inRaw := s.Handle(peer, encode(command{request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID}, Kind: "input", Text: "Hello Edzet"}))
	if _, _, _, err := transport.UnpackFrame(inRaw, transport.MaxFramePayload); err != nil || disp.keyText != "Hello Edzet" {
		t.Fatalf("input text failed: err=%v got=%q", err, disp.keyText)
	}
	keyRaw := s.Handle(peer, encode(command{request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID}, Kind: "input", Key: "Enter"}))
	if _, _, _, err := transport.UnpackFrame(keyRaw, transport.MaxFramePayload); err != nil || disp.keyName != "Enter" {
		t.Fatalf("input key failed: err=%v got=%q", err, disp.keyName)
	}
	// Combined text + Enter (sent by Android IME Send/Done action).
	bothRaw := s.Handle(peer, encode(command{request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID}, Kind: "input", Text: "search query", Key: "Enter"}))
	if _, _, _, err := transport.UnpackFrame(bothRaw, transport.MaxFramePayload); err != nil || disp.keyText != "search query" || disp.keyName != "Enter" {
		t.Fatalf("combined text+key input failed: err=%v text=%q key=%q", err, disp.keyText, disp.keyName)
	}
	if !bytes.Equal(s.Handle(peer, encode(command{request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID}, Kind: "input", Text: "ok", Key: "F12"})), failure("invalid")) {
		t.Fatal("combined text + disallowed key accepted")
	}
	if !bytes.Equal(s.Handle(peer, encode(command{request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID}, Kind: "input"})), failure("invalid")) {
		t.Fatal("empty input accepted")
	}

	// 6. Viewport sync override + automatic clear on peer disconnect!
	if !bytes.Equal(s.Handle(peer, encode(command{request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID}, Kind: "viewport", Width: 100, Height: 800})), failure("invalid")) {
		t.Fatal("out-of-bounds viewport accepted")
	}
	vpRaw := s.Handle(peer, encode(command{
		request: request{Op: "browser", ProjectID: p, DocumentID: doc.ID},
		Kind:    "viewport",
		Width:   390,
		Height:  844,
		DPR:     2,
		Mobile:  true,
	}))
	if _, _, _, err := transport.UnpackFrame(vpRaw, transport.MaxFramePayload); err != nil {
		t.Fatalf("viewport set failed: %v", err)
	}
	disconnect()
	deadline := time.Now().Add(time.Second)
	for {
		disp.mu.Lock()
		cleared := len(disp.clearedTabs) == 1 && disp.clearedTabs[0] == "tab-v2"
		disp.mu.Unlock()
		if cleared {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("viewport override was not cleared on peer disconnect")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
