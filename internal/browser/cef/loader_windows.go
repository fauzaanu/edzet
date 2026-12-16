package cef

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"edzet/internal/browser"
	wv "edzet/internal/browser/cef/webview2"
	"edzet/internal/model"

	"github.com/wailsapp/go-webview2/webviewloader"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

var (
	user32                = windows.NewLazySystemDLL("user32.dll")
	procCreateWindow      = user32.NewProc("CreateWindowExW")
	procSetWindowPos      = user32.NewProc("SetWindowPos")
	procShowWindow        = user32.NewProc("ShowWindow")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procPostThreadMessage = user32.NewProc("PostThreadMessageW")
	errStopped            = errors.New("Edzet Browser has stopped")
	modalLoopDepth        atomic.Int32
)

func InstallAppProtocolHook() error  { return nil }
func AppProtocolHookInstalled() bool { return false }
func EnterModalLoop()                { modalLoopDepth.Add(1) }
func LeaveModalLoop() {
	if modalLoopDepth.Add(-1) < 0 {
		modalLoopDepth.Store(0)
	}
}
func ModalLoopDepth() int { return int(modalLoopDepth.Load()) }

// Use an independent WebView2 environment with no Wails bindings, injected
// JavaScript, Edzet asset server or shared app profile. Its STA owns every
// native object and pumps the browser independently of the desktop shell.
type windowsLoader struct {
	sta atomic.Pointer[apartment]
}
type apartment struct {
	id      uint32
	jobs    chan func()
	done    chan struct{}
	ready   chan error
	cb      LiveCallbacks
	env     *wv.Object[wv.Environment]
	profile *wv.Object[wv.Profile2]
	tabs    map[string]*windowsTab
}
type windowsTab struct {
	id              string
	host            uintptr
	controller      *wv.Object[wv.Controller]
	view            *wv.ICoreWebView2
	extra           *wv.Object[wv.View22]
	dialog          *wv.Object[wv.Dialog]
	deferral        *wv.Object[wv.Deferral]
	loading         bool
	lastBounds      *browser.ViewportRect
	shown           bool
	visibilityKnown bool
}

var _ LiveBridge = (*windowsLoader)(nil)

func newNativeLoader() Loader { return &windowsLoader{} }
func (*windowsLoader) LoadRuntime(path, _ string) (*RuntimeHandle, error) {
	version, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	if err != nil || version == "" {
		return nil, browser.NewError(browser.ErrEngineNotInstalled, "Install or repair Microsoft Edge WebView2 Runtime.")
	}
	return &RuntimeHandle{FrameworkPath: path}, nil
}
func (*windowsLoader) UnloadRuntime(*RuntimeHandle) error { return nil }
func (*windowsLoader) ScheduleMessagePumpWork(int64)      {}

const (
	dispatchMessage = 0x8000 + 42 // WM_APP
	startupTimeout  = 30 * time.Second
)

func (l *windowsLoader) InitCEF(handle *RuntimeHandle, cfg LiveInitConfig, cb LiveCallbacks) error {
	if !filepath.IsAbs(cfg.RootCachePath) {
		return errors.New("Edzet Browser needs an absolute profile directory")
	}
	a := &apartment{jobs: make(chan func(), 128), done: make(chan struct{}), ready: make(chan error, 1), cb: cb, tabs: make(map[string]*windowsTab)}
	started := make(chan struct{})
	go a.run(filepath.Join(cfg.RootCachePath, browser.DefaultProfileID), started)
	<-started
	select {
	case err := <-a.ready:
		if err != nil {
			return err
		}
	case <-time.After(startupTimeout):
		a.stop()
		return errors.New("WebView2 initialization timed out")
	}
	l.sta.Store(a)
	handle.Initialized = true
	return nil
}

func (a *apartment) run(folder string, started chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(a.done)
	a.id = windows.GetCurrentThreadId()
	var msg w32.MSG
	w32.PeekMessage(&msg, 0, 0, 0, 0)
	close(started)
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		a.ready <- err
		return
	}
	defer windows.CoUninitialize()
	if err := webviewloader.CreateCoreWebView2EnvironmentWithOptions(a, webviewloader.WithUserDataFolder(folder)); err != nil {
		a.ready <- err
		return
	}
	for int32(w32.GetMessage(&msg, 0, 0, 0)) > 0 {
		if msg.Hwnd == 0 && msg.Message == dispatchMessage {
			select {
			case job := <-a.jobs:
				job()
			default:
			}
			continue
		}
		w32.TranslateMessage(&msg)
		w32.DispatchMessage(&msg)
	}
	for _, t := range a.tabs {
		t.close()
	}
	releaseCOM(a.profile)
	releaseCOM(a.env)
}

func (a *apartment) EnvironmentCompleted(hr webviewloader.HRESULT, env *webviewloader.ICoreWebView2Environment) webviewloader.HRESULT {
	if hr < 0 || env == nil {
		a.ready <- fmt.Errorf("creating WebView2 environment failed (0x%08x)", uint32(hr))
		w32.PostQuitMessage(0)
		return 0
	}
	a.env = (*wv.Object[wv.Environment])(unsafe.Pointer(env))
	a.env.Vtbl.AddRef.Call(address(a.env))
	a.ready <- nil
	return 0
}
func (a *apartment) stop() { procPostThreadMessage.Call(uintptr(a.id), 0x12, 0, 0) } // WM_QUIT
func (l *windowsLoader) ShutdownCEF() error {
	a := l.sta.Swap(nil)
	if a == nil {
		return nil
	}
	a.stop()
	if windows.GetCurrentThreadId() == a.id {
		return nil
	}
	select {
	case <-a.done:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("WebView2 shutdown timed out")
	}
}
func (a *apartment) dispatch(fn func() error) error {
	if a == nil {
		return errStopped
	}
	if windows.GetCurrentThreadId() == a.id {
		return fn()
	}
	reply := make(chan error, 1)
	select {
	case a.jobs <- func() { reply <- fn() }:
	case <-a.done:
		return errStopped
	}
	if ok, _, err := procPostThreadMessage.Call(uintptr(a.id), dispatchMessage, 0, 0); ok == 0 {
		return err
	}
	select {
	case err := <-reply:
		return err
	case <-a.done:
		return errStopped
	}
}
func (l *windowsLoader) dispatch(fn func() error) error { return l.sta.Load().dispatch(fn) }
func (l *windowsLoader) withTab(id string, fn func(*windowsTab) error) error {
	a := l.sta.Load()
	return a.dispatch(func() error {
		tab := a.tabs[id]
		if tab == nil {
			return browser.NewError(model.ErrNotFound, "Browser tab is closed")
		}
		return fn(tab)
	})
}
func (l *windowsLoader) withView(id string, fn func(*wv.ICoreWebView2) error) error {
	return l.withTab(id, func(t *windowsTab) error { return fn(t.view) })
}

func (l *windowsLoader) OpenLiveTab(cfg LiveTabConfig) error {
	a := l.sta.Load()
	if cfg.ParentWindowHandle == 0 {
		return errors.New("Edzet Browser window is not ready")
	}
	if a == nil {
		return errStopped
	}
	if windows.GetCurrentThreadId() == a.id {
		return errors.New("cannot await controller creation on the WebView2 thread")
	}
	ready := make(chan error, 1)
	var expired atomic.Bool
	err := a.dispatch(func() error {
		host, err := l.CreateChildView(cfg.ParentWindowHandle, cfg.Bounds)
		if err != nil {
			return err
		}
		t := &windowsTab{id: cfg.TabID, host: host}
		h := newWinHandler(func(hr, controller uintptr) uintptr {
			if int32(hr) < 0 || controller == 0 {
				t.close()
				ready <- fmt.Errorf("creating WebView2 tab failed (0x%08x)", uint32(hr))
				return 0
			}
			t.controller = (*wv.Object[wv.Controller])(winPointer(controller))
			t.controller.Vtbl.AddRef.Call(controller)
			if expired.Load() {
				t.close()
				return 0
			}
			if err := t.setup(a, cfg); err != nil {
				t.close()
				ready <- err
				return 0
			}
			a.tabs[cfg.TabID] = t
			a.cb.OnAfterCreated(t.id, 0, host)
			ready <- nil
			return 0
		})
		defer h.release()
		err = winCall(a.env.Vtbl.CreateController, address(a.env), host, address(h))
		if err != nil {
			t.close()
		}
		return err
	})
	if err != nil {
		return err
	}
	select {
	case err := <-ready:
		return err
	case <-a.done:
		return errStopped
	case <-time.After(startupTimeout):
		expired.Store(true)
		_ = l.CloseLiveTab(cfg.TabID)
		return errors.New("WebView2 tab creation timed out")
	}
}
func (t *windowsTab) setup(a *apartment, cfg LiveTabConfig) error {
	var err error
	t.view, err = readCOM[wv.Object[wv.Controller], *wv.ICoreWebView2](t.controller, t.controller.Vtbl.GetCoreWebView2)
	if err != nil {
		return err
	}
	t.extra, err = query[wv.ICoreWebView2, wv.View22](t.view, "{db75dfc7-a857-4632-a398-6969dde26c0a}")
	if err != nil {
		return fmt.Errorf("update Microsoft Edge WebView2 Runtime for request filtering: %w", err)
	}
	if a.profile == nil {
		profile, err := readCOM[wv.Object[wv.View22], *wv.Object[wv.Unknown]](t.extra, t.extra.Vtbl.GetProfile)
		if err != nil {
			return err
		}
		defer releaseCOM(profile)
		a.profile, err = query[wv.Object[wv.Unknown], wv.Profile2](profile, "{fa740d4b-5eae-4344-a8ad-74be31925397}")
		if err != nil {
			return err
		}
	}
	if err := t.configure(a); err != nil {
		return err
	}
	if err := t.resize(cfg.Bounds); err != nil {
		return err
	}
	if err := t.visible(cfg.Visible); err != nil {
		return err
	}
	return setString(t.view, t.view.Vtbl.Navigate, cfg.URL)
}
func (t *windowsTab) close() {
	t.finishDialog(false, "")
	if t.controller != nil {
		t.controller.Vtbl.Close.Call(address(t.controller))
	}
	releaseCOM(t.extra)
	releaseCOM(t.view)
	releaseCOM(t.controller)
	procDestroyWindow.Call(t.host)
}
func (l *windowsLoader) CloseLiveTab(id string) error {
	a := l.sta.Load()
	return a.dispatch(func() error {
		if t := a.tabs[id]; t != nil {
			delete(a.tabs, id)
			t.close()
		}
		return nil
	})
}

// The sibling HWND clips the web content to Edzet's viewport. Create it
// hidden; the manager reveals only the foreground tab, outside modal UI.
func (*windowsLoader) CreateChildView(parent uintptr, _ browser.ViewportRect) (uintptr, error) {
	class, _ := windows.UTF16PtrFromString("STATIC")
	const style = 0x40000000 | 0x02000000 | 0x04000000 // WS_CHILD | WS_CLIPCHILDREN | WS_CLIPSIBLINGS
	host, _, err := procCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, style, 0, 0, 0, 0, parent, 0, 0, 0)
	if host == 0 {
		return 0, fmt.Errorf("create browser viewport: %w", err)
	}
	return host, nil
}
func (*windowsLoader) DestroyChildView(host uintptr) error { procDestroyWindow.Call(host); return nil }
func (*windowsLoader) SetChildViewBounds(host uintptr, b browser.ViewportRect) error {
	if err := positionHost(host, pixels(b)); err != nil {
		return err
	}
	return clipHost(host, b)
}
func (*windowsLoader) SetChildViewVisible(host uintptr, v bool) error {
	if !v {
		procShowWindow.Call(host, w32.SW_HIDE)
		return nil
	}
	return revealHost(host)
}

// Wails embeds its own full-client WebView2 under the same parent. Showing
// a child alone can leave it behind that sibling. Raise only the selected
// host, without activating the window or disturbing its clipping region.
func revealHost(host uintptr) error {
	const flags = w32.SWP_NOACTIVATE | w32.SWP_NOMOVE | w32.SWP_NOSIZE | w32.SWP_SHOWWINDOW
	ok, _, err := procSetWindowPos.Call(host, uintptr(w32.HWND_TOP), 0, 0, 0, 0, flags)
	if ok == 0 {
		return fmt.Errorf("show browser viewport: %w", err)
	}
	return nil
}

// Cached controller visibility says nothing about the current sibling order.
// Check the child's own style since its parent may be hidden or minimized.
func (t *windowsTab) ensureForeground() error {
	if t.visibilityKnown && t.shown {
		h := w32.HWND(t.host)
		if w32.GetWindow(h, w32.GW_HWNDPREV) != 0 || w32.GetWindowLong(h, w32.GWL_STYLE)&w32.WS_VISIBLE == 0 {
			return revealHost(t.host)
		}
	}
	return nil
}

func pixels(b browser.ViewportRect) windows.Rect {
	scale := b.DeviceScaleFactor
	if scale <= 0 {
		scale = 1
	}
	px := func(d float64) int32 { return int32(math.Round(d * scale)) }
	return windows.Rect{Left: px(b.X), Top: px(b.Y), Right: px(b.X + b.Width), Bottom: px(b.Y + b.Height)}
}
func positionHost(host uintptr, r windows.Rect) error {
	const flags = w32.SWP_NOACTIVATE | w32.SWP_NOZORDER
	ok, _, err := procSetWindowPos.Call(host, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), flags)
	if ok == 0 {
		return err
	}
	return nil
}

// The STA owns this cache. A moved cutout only changes the HWND region.
// A moved host can change its pixel size at fractional display scales.
func (t *windowsTab) resize(b browser.ViewportRect) error {
	r := pixels(b)
	move, size, clip := true, true, true
	if last := t.lastBounds; last != nil {
		if *last == b {
			return t.ensureForeground()
		}
		prev := pixels(*last)
		move = prev != r
		size = prev.Right-prev.Left != r.Right-r.Left || prev.Bottom-prev.Top != r.Bottom-r.Top
		clip = size || last.Chrome != b.Chrome || last.DeviceScaleFactor != b.DeviceScaleFactor
	}
	// If any native call fails, the next update must repair partial changes.
	t.lastBounds = nil
	if move {
		if err := positionHost(t.host, r); err != nil {
			return err
		}
	}
	if clip {
		if err := clipHost(t.host, b); err != nil {
			return err
		}
	}
	if size {
		if err := t.setControllerBounds(r); err != nil {
			return err
		}
	}
	if move {
		if err := winCall(t.controller.Vtbl.NotifyParentWindowPositionChanged, address(t.controller)); err != nil {
			return err
		}
	}
	t.lastBounds = &b
	return t.ensureForeground()
}

func (t *windowsTab) setControllerBounds(r windows.Rect) error {
	bounds := windows.Rect{Right: r.Right - r.Left, Bottom: r.Bottom - r.Top}
	// A RECT is passed indirectly on Windows x64 but in two integer
	// registers on ARM64, as specified by the platform calling conventions.
	var err error
	if runtime.GOARCH == "arm64" {
		words := *(*[2]uintptr)(unsafe.Pointer(&bounds))
		err = winCall(t.controller.Vtbl.PutBounds, address(t.controller), words[0], words[1])
	} else {
		err = winCall(t.controller.Vtbl.PutBounds, address(t.controller), uintptr(unsafe.Pointer(&bounds)))
	}
	return err
}
func (t *windowsTab) visible(v bool) error {
	if t.visibilityKnown && t.shown == v {
		return t.ensureForeground()
	}
	t.visibilityKnown = false
	if !v {
		procShowWindow.Call(t.host, w32.SW_HIDE)
	}
	if err := winCall(t.controller.Vtbl.PutIsVisible, address(t.controller), winBool(v)); err != nil {
		return err
	}
	if v {
		if err := revealHost(t.host); err != nil {
			return err
		}
	}
	t.visibilityKnown, t.shown = true, v
	return nil
}
func (l *windowsLoader) SetBoundsLiveTab(id string, b browser.ViewportRect) error {
	return l.withTab(id, func(t *windowsTab) error { return t.resize(b) })
}
func (l *windowsLoader) SetVisibleLiveTab(id string, v bool) error {
	return l.withTab(id, func(t *windowsTab) error { return t.visible(v) })
}
func (l *windowsLoader) NavigateLiveTab(id, url string) error {
	return l.withView(id, func(v *wv.ICoreWebView2) error { return setString(v, v.Vtbl.Navigate, url) })
}
func (l *windowsLoader) GoBackLiveTab(id string) error {
	return l.withView(id, func(v *wv.ICoreWebView2) error { return winCall(v.Vtbl.GoBack, address(v)) })
}
func (l *windowsLoader) GoForwardLiveTab(id string) error {
	return l.withView(id, func(v *wv.ICoreWebView2) error { return winCall(v.Vtbl.GoForward, address(v)) })
}
func (l *windowsLoader) ReloadLiveTab(id string, ignoreCache bool) error {
	return l.withView(id, func(v *wv.ICoreWebView2) error {
		if ignoreCache {
			return callDevTools(v, "", "Page.reload", `{"ignoreCache":true}`, func(string, error) {})
		}
		return winCall(v.Vtbl.Reload, address(v))
	})
}
func (l *windowsLoader) StopLiveTab(id string) error {
	return l.withView(id, func(v *wv.ICoreWebView2) error { return winCall(v.Vtbl.Stop, address(v)) })
}
func (l *windowsLoader) SetZoomLiveTab(id string, level float64) error {
	return l.withTab(id, func(t *windowsTab) error {
		return winCall(t.controller.Vtbl.PutZoomFactor, address(t.controller), uintptr(math.Float64bits(math.Pow(1.2, level))))
	})
}
func (l *windowsLoader) SetMutedLiveTab(id string, mute bool) error {
	return l.withTab(id, func(t *windowsTab) error { return winCall(t.extra.Vtbl.PutIsMuted, address(t.extra), winBool(mute)) })
}
