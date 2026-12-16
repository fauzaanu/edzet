package cef

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"edzet/internal/browser"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

func TestWebView2PhysicalBounds(t *testing.T) {
	got := pixels(browser.ViewportRect{X: 245, Y: 44, Width: 1001, Height: 530, DeviceScaleFactor: 1.5})
	if got != (windows.Rect{Left: 368, Top: 66, Right: 1869, Bottom: 861}) {
		t.Fatal(got)
	}
}

// Run against the installed Windows runtime with a hidden top-level parent.
// No desktop window is shown and no public website or user profile is used.
func TestWebView2HiddenPageAndConfinement(t *testing.T) {
	if ver, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil || ver == "" {
		t.Skip("system WebView2 runtime unavailable")
	}
	var hits atomic.Int32
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) }))
	defer blocked.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!doctype html><title>Edzet check</title><main>ready</main><img src="%s/private">`, blocked.URL)
	}))
	defer page.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	// Chromium may release profile files shortly after the controller closes.
	profile, err := os.MkdirTemp("", "edzet-webview2-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(profile)
	backend := NewBackend(BackendOptions{})
	loader := backend.loader.(*windowsLoader)
	events := make(chan browser.TabEvent, 100)
	var parent uintptr
	err = backend.Init(ctx, browser.BackendConfig{
		FrameworkPath: "WebView2", ProfilesRoot: profile, URLPolicy: browser.NewURLPolicy(blocked.URL),
		ParentWindowHandleProvider: func() uintptr { return parent },
		OnTabEvent: func(ev browser.TabEvent) {
			select {
			case events <- ev:
			default:
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Shutdown(ctx)
	err = loader.dispatch(func() error {
		class, _ := windows.UTF16PtrFromString("STATIC")
		var createErr error
		parent, _, createErr = procCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, 0x80000000, 0, 0, 800, 600, 0, 0, 0, 0)
		if parent == 0 {
			return createErr
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer loader.dispatch(func() error { return loader.DestroyChildView(parent) })
	const tab = "native-test"
	if _, err := backend.OpenTab(ctx, browser.OpenTabRequest{TabID: tab, URL: page.URL, Bounds: &browser.ViewportRect{Width: 800, Height: 600, DeviceScaleFactor: 1}}); err != nil {
		t.Fatal(err)
	}
	defer backend.CloseTab(ctx, tab)
	provider := backend.CDPProvider()
	defer provider.Close()
	loaded := false
	for !loaded {
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for WebView2 page")
		case ev := <-events:
			if ev.Kind == browser.TabEventError {
				t.Fatal(ev.Error)
			}
			if ev.Kind == browser.TabEventStatus && ev.Status == browser.NavStatusLoaded {
				result, err := provider.Evaluate(ctx, "", tab, browser.EvalRequest{Expression: `document.querySelector("main")?.textContent + ":" + typeof window.wails`})
				if err != nil {
					t.Fatal(err)
				}
				loaded = result.Value == "ready:undefined"
			}
		}
	}
	// Verify that repeated measurements and changing cutouts keep this exact
	// document alive, even with a hidden parent and fractional pixel scaling.
	if _, err := provider.Evaluate(ctx, "", tab, browser.EvalRequest{Expression: "window.edzetTest = 42"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		rect := browser.ViewportRect{Width: 480 + float64(i), Height: 360, DeviceScaleFactor: 1.5}
		for _, x := range []float64{8, 8, 90} {
			rect.Chrome[0] = [5]float64{x, 12, 60, 30, 15}
			if err := backend.SetBounds(ctx, tab, rect); err != nil {
				t.Fatal(err)
			}
		}
	}
	state, err := provider.Evaluate(ctx, "", tab, browser.EvalRequest{Expression: "String(window.edzetTest)"})
	if err != nil || state.Value != "42" {
		t.Fatalf("lost live page across resizes: %v, %v", state.Value, err)
	}
	if hits.Load() != 0 {
		t.Fatal("a blocked loopback request reached the server")
	}
	if err := backend.ClearBrowsingData(ctx); err != nil {
		t.Fatal(err)
	}
}
