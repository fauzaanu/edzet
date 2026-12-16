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
	"github.com/wailsapp/wails/v3/pkg/w32"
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
	var parent, shell uintptr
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
		// Model the full-client sibling created by the Wails WebView2.
		shell, _, createErr = procCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, w32.WS_CHILD|w32.WS_VISIBLE, 0, 0, 800, 600, parent, 0, 0, 0)
		if shell == 0 {
			return createErr
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer loader.dispatch(func() error { return loader.DestroyChildView(parent) })
	const tab = "native-test"
	bounds := browser.ViewportRect{Width: 800, Height: 600, DeviceScaleFactor: 1}
	if _, err := backend.OpenTab(ctx, browser.OpenTabRequest{TabID: tab, URL: page.URL, Bounds: &bounds, Visible: true}); err != nil {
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
	// A working DOM is insufficient: the HWND can be entirely behind Wails.
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	front := func(id string) {
		t.Helper()
		check(loader.withTab(id, func(tab *windowsTab) error {
			h := w32.HWND(tab.host)
			if w32.GetWindow(w32.HWND(parent), w32.GW_CHILD) != h || w32.GetWindowLong(h, w32.GWL_STYLE)&w32.WS_VISIBLE == 0 {
				return fmt.Errorf("tab %s hidden or covered by sibling", id)
			}
			if number(tab.controller, tab.controller.Vtbl.GetIsVisible) == 0 {
				return fmt.Errorf("tab %s controller is hidden", id)
			}
			return nil
		}))
	}
	cover := func() {
		t.Helper()
		check(loader.dispatch(func() error {
			ok, _, err := procSetWindowPos.Call(shell, uintptr(w32.HWND_TOP), 0, 0, 800, 600, w32.SWP_NOACTIVATE)
			if ok == 0 {
				return err
			}
			return nil
		}))
	}
	front(tab)
	cover()
	check(backend.SetVisible(ctx, tab, true))
	front(tab)
	cover()
	check(backend.SetBounds(ctx, tab, bounds))
	front(tab)
	check(backend.SetVisible(ctx, tab, false))
	cover()
	check(backend.SetBounds(ctx, tab, bounds))
	check(loader.withTab(tab, func(t *windowsTab) error {
		if w32.GetWindowLong(w32.HWND(t.host), w32.GWL_STYLE)&w32.WS_VISIBLE != 0 {
			return fmt.Errorf("bounds update revealed tab under overlay")
		}
		return nil
	}))
	const other = "second-tab"
	_, err = backend.OpenTab(ctx, browser.OpenTabRequest{TabID: other, URL: page.URL, Bounds: &bounds, Visible: true})
	check(err)
	defer backend.CloseTab(ctx, other)
	front(other)
	check(backend.SetVisible(ctx, other, false))
	cover()
	check(backend.SetVisible(ctx, tab, true))
	front(tab)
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
	// Reassert stacking after moving a scaled cutout. The page must still
	// receive input outside the floating control, and Wails inside it.
	cover()
	check(backend.SetVisible(ctx, tab, true))
	front(tab)
	check(loader.withTab(tab, func(t *windowsTab) error {
		region, _, err := newRegion.Call(0, 0, 0, 0)
		if region == 0 {
			return err
		}
		defer freeRegion.Call(region)
		if ok, _, _ := user32.NewProc("GetWindowRgn").Call(t.host, region); ok == 0 {
			return fmt.Errorf("missing viewport region")
		}
		contains := gdi32Chrome.NewProc("PtInRegion")
		inCard, _, _ := contains.Call(region, 180, 40)
		inPage, _, _ := contains.Call(region, 60, 40)
		if inCard != 0 || inPage == 0 {
			return fmt.Errorf("unexpected viewport clipping after restore")
		}
		return nil
	}))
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
