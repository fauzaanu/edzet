package cef

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"edzet/internal/browser"
	"edzet/internal/browser/cdp"
)

// The optional integration test launches a clean headless shell with a
// synthetic page. It never connects to an existing browser or profile.
type headlessPage struct {
	*fakeLoader
	client *cdp.Client
}

func (p *headlessPage) callPage(ctx context.Context, id, method string, params, out any) error {
	if id != "fixture" {
		return errPageUnavailable
	}
	return p.client.Call(ctx, "", method, params, out)
}

func TestRemoteHeadlessPage(t *testing.T) {
	shell := os.Getenv("EDZET_TEST_HEADLESS_SHELL")
	if shell == "" {
		t.Skip("set EDZET_TEST_HEADLESS_SHELL to chrome-headless-shell")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dir := t.TempDir()
	fixture := `<style>*{margin:0}div{height:100vh;background:red}section{height:100vh;background:blue}</style><div onclick="this.style.background='lime'"></div><section></section>`
	cmd := exec.CommandContext(ctx, shell, "--headless", "--disable-background-networking", "--user-data-dir="+dir, "--remote-debugging-port=0", "--window-size=640,480", "data:text/html,"+url.PathEscape(fixture))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	var ws string
	for ws == "" {
		if ctx.Err() != nil {
			t.Fatal("headless page did not start")
		}
		time.Sleep(40 * time.Millisecond)
		data, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
		if err != nil {
			continue
		}
		port, _, ok := strings.Cut(string(data), "\n")
		if !ok {
			continue
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+port+"/json/list", nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			continue
		}
		var targets []devToolsTarget
		err = json.NewDecoder(res.Body).Decode(&targets)
		res.Body.Close()
		if err == nil && len(targets) == 1 && strings.HasPrefix(targets[0].URL, "data:text/html,") {
			ws = targets[0].WebSocketDebuggerURL
		}
	}
	transport, err := cdp.DialWebSocket(ctx, ws)
	if err != nil {
		t.Fatal("headless transport unavailable")
	}
	client := cdp.NewClient(transport)
	defer client.Close()
	b := &Backend{loader: &headlessPage{newFakeLoader(), client}, loaded: true, tabs: map[string]*cefTab{"fixture": {state: browser.TabState{Visible: true}}}}
	color := func(channel int) {
		t.Helper()
		for attempt := 1; ctx.Err() == nil; attempt++ {
			data, err := b.CapturePage(ctx, "fixture")
			if err != nil {
				t.Fatal(err)
			}
			img, err := jpeg.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			r, g, blue, _ := img.At(80, 80).RGBA()
			channels := []uint32{r, g, blue}
			if channels[channel] > 60000 && channels[(channel+1)%3] < 1000 && channels[(channel+2)%3] < 1000 {
				t.Logf("channel %d ready after %d capture(s)", channel, attempt)
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("missing color channel %d", channel)
	}
	color(0)
	if err := b.PagePointer(ctx, "fixture", "click", .5, .5, 0, 0, func() bool { return false }); err == nil {
		t.Fatal("stale input accepted")
	}
	color(0)
	start := time.Now()
	if err := b.PagePointer(ctx, "fixture", "click", .5, .5, 0, 0, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	color(1)
	t.Logf("click to changed JPEG pixel %v", time.Since(start))
	start = time.Now()
	if err := b.PagePointer(ctx, "fixture", "scroll", .5, .5, 0, 750, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	color(2)
	t.Logf("scroll to changed JPEG pixel %v", time.Since(start))
}

type mockPageCaller struct {
	*fakeLoader
	calls       []string
	params      []any
	failWebP    bool
	layoutCalls int
}

func (m *mockPageCaller) callPage(_ context.Context, _ string, method string, params, out any) error {
	m.calls = append(m.calls, method)
	m.params = append(m.params, params)
	switch method {
	case "Page.getLayoutMetrics":
		m.layoutCalls++
		return json.Unmarshal([]byte(`{"cssVisualViewport":{"clientWidth":1200,"clientHeight":800}}`), out)
	case "Page.captureScreenshot":
		p, _ := params.(map[string]any)
		if m.failWebP && p["format"] == "webp" {
			return errPageUnavailable
		}
		return json.Unmarshal([]byte(`{"data":"AQID"}`), out)
	}
	return nil
}

func TestCEFRemoteLayoutCacheViewportAndKeyboard(t *testing.T) {
	ctx := t.Context()
	caller := &mockPageCaller{fakeLoader: newFakeLoader(), failWebP: true}
	tab := &cefTab{state: browser.TabState{ID: "t1", Visible: true, Epoch: 1}, dpr: 2}
	b := &Backend{
		loader: caller,
		loaded: true,
		tabs:   map[string]*cefTab{"t1": tab},
	}

	// CapturePageOptions queries layout metrics once, applies clip scale, and falls back from webp to jpeg.
	data, format, cssW, cssH, err := b.CapturePageOptions(ctx, "t1", browser.CaptureOptions{
		Format:   "webp",
		Quality:  75,
		MaxWidth: 1200,
	})
	if err != nil || format != "jpeg" || len(data) != 3 || cssW != 1200 || cssH != 800 {
		t.Fatalf("CapturePageOptions failed: err=%v format=%q css=%vx%v", err, format, cssW, cssH)
	}
	if caller.layoutCalls != 1 {
		t.Fatalf("expected 1 layout metrics call, got %d", caller.layoutCalls)
	}

	// Subsequent PagePointer calls in the same epoch reuse cached layout metrics!
	if err := b.PagePointer(ctx, "t1", "scroll", 0.5, 0.5, 10, -50, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := b.PagePointer(ctx, "t1", "click", 0.25, 0.5, 0, 0, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if caller.layoutCalls != 1 {
		t.Fatalf("layout metrics cache missed in same epoch: %d calls", caller.layoutCalls)
	}

	// SetRemoteViewport invalidates cached layout metrics.
	if err := b.SetRemoteViewport(ctx, "t1", browser.RemoteViewportOverride{Width: 390, Height: 844, DPR: 2, Mobile: true}); err != nil {
		t.Fatal(err)
	}
	if err := b.PagePointer(ctx, "t1", "scroll", 0.5, 0.5, 0, 100, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if caller.layoutCalls != 2 {
		t.Fatalf("expected layout metrics refresh after viewport change, got %d", caller.layoutCalls)
	}

	// Reset viewport works even if tab is hidden (e.g. during disconnect cleanup).
	tab.state.Visible = false
	if err := b.SetRemoteViewport(ctx, "t1", browser.RemoteViewportOverride{Reset: true}); err != nil {
		t.Fatal(err)
	}
	tab.state.Visible = true

	// Keyboard text & allowlisted key dispatch.
	if err := b.PageKeyboard(ctx, "t1", "hello", "", func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := b.PageKeyboard(ctx, "t1", "", "Enter", func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := b.PageKeyboard(ctx, "t1", "search query", "Enter", func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := b.PageKeyboard(ctx, "t1", "", "F12", func() bool { return true }); err == nil {
		t.Fatal("accepted disallowed key")
	}
}
