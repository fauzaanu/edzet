//go:build darwin && cgo

package cef

/*
#cgo darwin CFLAGS: -fobjc-arc -I${SRCDIR}/cefheaders
#cgo darwin LDFLAGS: -framework Cocoa -framework Foundation -framework QuartzCore
#include "bridge_darwin.h"
#include "loader_darwin.h"
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"

	"edzet/internal/browser"
	"edzet/internal/model"
)

// The C bridge copies the entire fixed-size geometry buffer.
var _ [C.EDZET_CHROME_VALUES]float64 = [browser.MaxChromeRects * 5]float64{}

// Compile-time check that darwinLoader implements LiveBridge.
var _ LiveBridge = darwinLoader{}

var (
	darwinBridgeMu sync.RWMutex
	darwinBridgeCB *LiveCallbacks
	darwinEventCh  chan func()
	darwinEventWG  sync.WaitGroup
)

func startDarwinEventLoop(cb LiveCallbacks) {
	darwinBridgeMu.Lock()
	// Stop any previous dispatcher cleanly.
	oldCh := darwinEventCh
	darwinEventCh = nil
	cbCopy := cb
	darwinBridgeCB = &cbCopy
	ch := make(chan func(), 256)
	darwinEventCh = ch
	darwinEventWG.Add(1)
	darwinBridgeMu.Unlock()

	if oldCh != nil {
		close(oldCh)
	}

	go func() {
		defer darwinEventWG.Done()
		for fn := range ch {
			fn()
		}
	}()
}

func stopDarwinEventLoop() {
	darwinBridgeMu.Lock()
	ch := darwinEventCh
	darwinEventCh = nil
	darwinBridgeCB = nil
	darwinBridgeMu.Unlock()

	if ch != nil {
		close(ch)
		darwinEventWG.Wait()
	}
}

func enqueueDarwinEvent(fn func(cb *LiveCallbacks)) {
	darwinBridgeMu.RLock()
	ch := darwinEventCh
	cb := darwinBridgeCB
	if ch == nil || cb == nil {
		darwinBridgeMu.RUnlock()
		return
	}
	select {
	case ch <- func() { fn(cb) }:
	default:
		// Drop only if queue is completely saturated to avoid blocking CEF UI thread.
	}
	darwinBridgeMu.RUnlock()
}

func currentDarwinCallbacks() *LiveCallbacks {
	darwinBridgeMu.RLock()
	cb := darwinBridgeCB
	darwinBridgeMu.RUnlock()
	return cb
}

// ProbeCoreSymbols verifies that a dynamically loaded CEF framework exports all
// required C-API symbols (for headless verification without creating a window).
func ProbeCoreSymbols(handle *RuntimeHandle) error {
	if handle == nil || handle.Handle == 0 {
		return browser.NewError(model.ErrUnavailable, "runtime handle is nil")
	}
	var missing [256]C.char
	if C.edzet_cef_probe_core_symbols(C.uintptr_t(handle.Handle), &missing[0], C.size_t(len(missing))) != 0 {
		return browser.NewError(model.ErrUnavailable, "missing required CEF symbol: "+C.GoString(&missing[0]))
	}
	return nil
}

func (darwinLoader) InitCEF(handle *RuntimeHandle, cfg LiveInitConfig, cb LiveCallbacks) error {
	if handle == nil || handle.Handle == 0 {
		return browser.NewError(model.ErrUnavailable, "CEF runtime handle is not loaded")
	}

	startDarwinEventLoop(cb)

	cRuntimeDir := C.CString(cfg.RuntimeDir)
	cFrameworkDir := C.CString(cfg.FrameworkDir)
	cHelperPath := C.CString(cfg.HelperPath)
	cRootCache := C.CString(cfg.RootCachePath)
	cUserAgent := C.CString(cfg.UserAgent)
	defer C.free(unsafe.Pointer(cRuntimeDir))
	defer C.free(unsafe.Pointer(cFrameworkDir))
	defer C.free(unsafe.Pointer(cHelperPath))
	defer C.free(unsafe.Pointer(cRootCache))
	defer C.free(unsafe.Pointer(cUserAgent))

	params := C.edzet_cef_bridge_init_params_t{
		runtime_dir:           cRuntimeDir,
		framework_dir:         cFrameworkDir,
		helper_path:           cHelperPath,
		root_cache_path:       cRootCache,
		user_agent:            cUserAgent,
		remote_debugging_port: C.int(cfg.RemoteDebugPort),
	}

	var errBuf [512]C.char
	if C.edzet_cef_bridge_init(C.uintptr_t(handle.Handle), &params, &errBuf[0], C.size_t(len(errBuf))) != 0 {
		stopDarwinEventLoop()
		msg := C.GoString(&errBuf[0])
		if msg == "" {
			msg = "cef_initialize failed"
		}
		return browser.NewError(model.ErrUnavailable, "failed to initialize CEF: "+msg)
	}
	handle.Initialized = true
	return nil
}

func (darwinLoader) ShutdownCEF() error {
	C.edzet_cef_bridge_shutdown()
	stopDarwinEventLoop()
	return nil
}

func (darwinLoader) OpenLiveTab(cfg LiveTabConfig) error {
	cTabID := C.CString(cfg.TabID)
	cProfileID := C.CString(cfg.ProfileID)
	cCachePath := C.CString(cfg.CachePath)
	cURL := C.CString(cfg.URL)
	defer C.free(unsafe.Pointer(cTabID))
	defer C.free(unsafe.Pointer(cProfileID))
	defer C.free(unsafe.Pointer(cCachePath))
	defer C.free(unsafe.Pointer(cURL))

	ephemeral := C.int(0)
	if cfg.Ephemeral {
		ephemeral = 1
	}
	visible := C.int(0)
	if cfg.Visible {
		visible = 1
	}

	params := C.edzet_cef_bridge_tab_params_t{
		tab_id:               cTabID,
		profile_id:           cProfileID,
		cache_path:           cCachePath,
		ephemeral:            ephemeral,
		url:                  cURL,
		parent_window_handle: C.uintptr_t(cfg.ParentWindowHandle),
		x:                    C.double(cfg.Bounds.X),
		y:                    C.double(cfg.Bounds.Y),
		width:                C.double(cfg.Bounds.Width),
		height:               C.double(cfg.Bounds.Height),
		visible:              visible,
	}
	for i, rect := range cfg.Bounds.Chrome {
		for j, value := range rect {
			params.chrome[i*5+j] = C.double(value)
		}
	}

	var errBuf [512]C.char
	if C.edzet_cef_bridge_open_tab(&params, &errBuf[0], C.size_t(len(errBuf))) != 0 {
		msg := C.GoString(&errBuf[0])
		if msg == "" {
			msg = "failed to create browser tab"
		}
		return browser.NewError(model.ErrUnavailable, fmt.Sprintf("open browser tab %s: %s", cfg.TabID, msg))
	}
	return nil
}

func (darwinLoader) CloseLiveTab(tabID string) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_cef_bridge_close_tab(cTabID)
	return nil
}

func (darwinLoader) NavigateLiveTab(tabID, url string) error {
	cTabID := C.CString(tabID)
	cURL := C.CString(url)
	defer C.free(unsafe.Pointer(cTabID))
	defer C.free(unsafe.Pointer(cURL))
	if C.edzet_cef_bridge_navigate(cTabID, cURL) != 0 {
		return browser.NewError(model.ErrUnavailable, "failed to navigate CEF tab")
	}
	return nil
}

func (darwinLoader) GoBackLiveTab(tabID string) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_cef_bridge_go_back(cTabID)
	return nil
}

func (darwinLoader) GoForwardLiveTab(tabID string) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_cef_bridge_go_forward(cTabID)
	return nil
}

func (darwinLoader) ReloadLiveTab(tabID string, ignoreCache bool) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	ic := C.int(0)
	if ignoreCache {
		ic = 1
	}
	C.edzet_cef_bridge_reload(cTabID, ic)
	return nil
}

func (darwinLoader) StopLiveTab(tabID string) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_cef_bridge_stop(cTabID)
	return nil
}

func (darwinLoader) SetZoomLiveTab(tabID string, zoomLevel float64) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_cef_bridge_set_zoom(cTabID, C.double(zoomLevel))
	return nil
}

func (darwinLoader) SetMutedLiveTab(tabID string, muted bool) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	m := C.int(0)
	if muted {
		m = 1
	}
	C.edzet_cef_bridge_set_muted(cTabID, m)
	return nil
}

func (darwinLoader) FindLiveTab(tabID, query string, forward, matchCase, findNext bool) error {
	cTabID := C.CString(tabID)
	cQuery := C.CString(query)
	defer C.free(unsafe.Pointer(cTabID))
	defer C.free(unsafe.Pointer(cQuery))
	fwd, mc, fn := C.int(0), C.int(0), C.int(0)
	if forward {
		fwd = 1
	}
	if matchCase {
		mc = 1
	}
	if findNext {
		fn = 1
	}
	C.edzet_cef_bridge_find(cTabID, cQuery, fwd, mc, fn)
	return nil
}

func (darwinLoader) StopFindLiveTab(tabID string, clearSelection bool) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	cs := C.int(0)
	if clearSelection {
		cs = 1
	}
	C.edzet_cef_bridge_stop_find(cTabID, cs)
	return nil
}

func (darwinLoader) SetBoundsLiveTab(tabID string, bounds browser.ViewportRect) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	C.edzet_cef_bridge_set_bounds(
		cTabID,
		C.double(bounds.X),
		C.double(bounds.Y),
		C.double(bounds.Width),
		C.double(bounds.Height),
		(*C.double)(unsafe.Pointer(&bounds.Chrome[0][0])),
	)
	return nil
}

func (darwinLoader) SetVisibleLiveTab(tabID string, visible bool) error {
	cTabID := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTabID))
	v := C.int(0)
	if visible {
		v = 1
	}
	C.edzet_cef_bridge_set_visible(cTabID, v)
	return nil
}

func (darwinLoader) ResolveJSDialogLiveTab(tabID string, accept bool, promptText string) error {
	cTabID := C.CString(tabID)
	cPrompt := C.CString(promptText)
	defer C.free(unsafe.Pointer(cTabID))
	defer C.free(unsafe.Pointer(cPrompt))
	a := C.int(0)
	if accept {
		a = 1
	}
	C.edzet_cef_bridge_resolve_jsdialog(cTabID, a, cPrompt)
	return nil
}

func (darwinLoader) ClearProfileLive(profileID string) error {
	cProfileID := C.CString(profileID)
	defer C.free(unsafe.Pointer(cProfileID))
	C.edzet_cef_bridge_clear_profile(cProfileID)
	return nil
}

// ---------------------------------------------------------------------------
// Exported C -> Go callbacks (invoked by bridge_darwin.m)
// ---------------------------------------------------------------------------

//export edzetGoOnAfterCreated
func edzetGoOnAfterCreated(cTabID *C.char, browserID C.int, viewHandle C.uintptr_t) {
	tabID := C.GoString(cTabID)
	bid := int(browserID)
	vh := uintptr(viewHandle)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnAfterCreated != nil {
			cb.OnAfterCreated(tabID, bid, vh)
		}
	})
}

//export edzetGoOnBeforeClose
func edzetGoOnBeforeClose(cTabID *C.char) {
	tabID := C.GoString(cTabID)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnBeforeClose != nil {
			cb.OnBeforeClose(tabID)
		}
	})
}

//export edzetGoOnAddressChange
func edzetGoOnAddressChange(cTabID *C.char, cURL *C.char) {
	tabID := C.GoString(cTabID)
	u := C.GoString(cURL)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnAddressChange != nil {
			cb.OnAddressChange(tabID, u)
		}
	})
}

//export edzetGoOnTitleChange
func edzetGoOnTitleChange(cTabID *C.char, cTitle *C.char) {
	tabID := C.GoString(cTabID)
	title := C.GoString(cTitle)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnTitleChange != nil {
			cb.OnTitleChange(tabID, title)
		}
	})
}

//export edzetGoOnFaviconChange
func edzetGoOnFaviconChange(cTabID *C.char, cFavicon *C.char) {
	tabID := C.GoString(cTabID)
	fav := C.GoString(cFavicon)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnFaviconChange != nil {
			cb.OnFaviconChange(tabID, fav)
		}
	})
}

//export edzetGoOnFullscreenChange
func edzetGoOnFullscreenChange(cTabID *C.char, fullscreen C.int) {
	tabID := C.GoString(cTabID)
	fs := fullscreen != 0
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnFullscreenChange != nil {
			cb.OnFullscreenChange(tabID, fs)
		}
	})
}

//export edzetGoOnLoadingStateChange
func edzetGoOnLoadingStateChange(cTabID *C.char, isLoading, canGoBack, canGoForward C.int) {
	tabID := C.GoString(cTabID)
	loading := isLoading != 0
	back := canGoBack != 0
	fwd := canGoForward != 0
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnLoadingStateChange != nil {
			cb.OnLoadingStateChange(tabID, loading, back, fwd)
		}
	})
}

//export edzetGoOnLoadError
func edzetGoOnLoadError(cTabID *C.char, errorCode C.int, cErrorText, cFailedURL *C.char) {
	tabID := C.GoString(cTabID)
	code := int(errorCode)
	errTxt := C.GoString(cErrorText)
	failedURL := C.GoString(cFailedURL)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnLoadError != nil {
			cb.OnLoadError(tabID, code, errTxt, failedURL)
		}
	})
}

//export edzetGoOnBeforeBrowse
func edzetGoOnBeforeBrowse(cTabID *C.char, cURL *C.char, isMainFrame, userGesture, isRedirect C.int) C.int {
	cb := currentDarwinCallbacks()
	if cb == nil || cb.OnBeforeBrowse == nil {
		return 0
	}
	if cb.OnBeforeBrowse(C.GoString(cTabID), C.GoString(cURL), isMainFrame != 0, userGesture != 0, isRedirect != 0) {
		return 1
	}
	return 0
}

//export edzetGoOnBeforeResourceLoad
func edzetGoOnBeforeResourceLoad(cTabID *C.char, cURL *C.char, cResourceType *C.char) C.int {
	cb := currentDarwinCallbacks()
	if cb == nil || cb.OnBeforeResourceLoad == nil {
		return 0
	}
	if cb.OnBeforeResourceLoad(C.GoString(cTabID), C.GoString(cURL), C.GoString(cResourceType)) {
		return 1
	}
	return 0
}

//export edzetGoOnBeforePopup
func edzetGoOnBeforePopup(cTabID *C.char, cTargetURL *C.char, disposition, userGesture C.int) C.int {
	cb := currentDarwinCallbacks()
	if cb == nil || cb.OnBeforePopup == nil {
		return 1
	}
	disp := mapCEFDisposition(int(disposition))
	if cb.OnBeforePopup(C.GoString(cTabID), C.GoString(cTargetURL), disp, userGesture != 0) {
		return 1
	}
	return 0
}

//export edzetGoOnRenderProcessTerminated
func edzetGoOnRenderProcessTerminated(cTabID *C.char, status, errorCode C.int, cErrorText *C.char) {
	tabID := C.GoString(cTabID)
	st := int(status)
	ec := int(errorCode)
	errTxt := C.GoString(cErrorText)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnRenderProcessTerminated != nil {
			cb.OnRenderProcessTerminated(tabID, st, ec, errTxt)
		}
	})
}

//export edzetGoOnFindResult
func edzetGoOnFindResult(cTabID *C.char, count, activeMatch, finalUpdate C.int) {
	tabID := C.GoString(cTabID)
	cnt := int(count)
	act := int(activeMatch)
	fin := finalUpdate != 0
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnFindResult != nil {
			cb.OnFindResult(tabID, cnt, act, fin)
		}
	})
}

//export edzetGoOnJSDialog
func edzetGoOnJSDialog(cTabID *C.char, cOriginURL *C.char, dialogType C.int, cMessage, cDefaultPrompt *C.char) {
	tabID := C.GoString(cTabID)
	origin := C.GoString(cOriginURL)
	dt := mapCEFJSDialogType(int(dialogType))
	msg := C.GoString(cMessage)
	prompt := C.GoString(cDefaultPrompt)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnJSDialog != nil {
			cb.OnJSDialog(tabID, origin, dt, msg, prompt)
		}
	})
}

//export edzetGoOnDialogClosed
func edzetGoOnDialogClosed(cTabID *C.char) {
	tabID := C.GoString(cTabID)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnDialogClosed != nil {
			cb.OnDialogClosed(tabID)
		}
	})
}

//export edzetGoOnContextMenuAddNote
func edzetGoOnContextMenuAddNote(cTabID *C.char, x, y C.int) {
	tabID := C.GoString(cTabID)
	px := int(x)
	py := int(y)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnContextMenuAddNote != nil {
			cb.OnContextMenuAddNote(tabID, px, py)
		}
	})
}

//export edzetGoOnBeforeDownload
func edzetGoOnBeforeDownload(cTabID, cDownloadURL, cOriginalURL, cSuggestedName, cMimeType *C.char, destPathBuf *C.char, destPathBufLen C.size_t) C.int {
	cb := currentDarwinCallbacks()
	if cb == nil || cb.OnBeforeDownload == nil || destPathBuf == nil || destPathBufLen == 0 {
		return 0
	}
	destPath, allow := cb.OnBeforeDownload(
		C.GoString(cTabID),
		C.GoString(cDownloadURL),
		C.GoString(cOriginalURL),
		C.GoString(cSuggestedName),
		C.GoString(cMimeType),
	)
	if !allow || destPath == "" {
		return 0
	}
	bufLen := int(destPathBufLen)
	if len(destPath)+1 > bufLen {
		return 0
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(destPathBuf)), bufLen)
	copy(dst, destPath)
	dst[len(destPath)] = 0
	return 1
}

//export edzetGoOnDownloadUpdated
func edzetGoOnDownloadUpdated(cTabID, cFullPath, cState *C.char, receivedBytes C.int64_t) {
	tabID := C.GoString(cTabID)
	fullPath := C.GoString(cFullPath)
	state := C.GoString(cState)
	received := int64(receivedBytes)
	enqueueDarwinEvent(func(cb *LiveCallbacks) {
		if cb.OnDownloadUpdated != nil {
			cb.OnDownloadUpdated(tabID, fullPath, state, received)
		}
	})
}

func mapCEFDisposition(d int) PopupDisposition {
	// Matches cef_window_open_disposition_t in cef_types.h:
	// 1=CURRENT_TAB, 3=NEW_FOREGROUND_TAB, 4=NEW_BACKGROUND_TAB, 5=NEW_POPUP, 6=NEW_WINDOW
	switch d {
	case 1:
		return PopupDispositionCurrentTab
	case 3:
		return PopupDispositionNewForegroundTab
	case 4:
		return PopupDispositionNewBackgroundTab
	case 5:
		return PopupDispositionNewPopup
	case 6:
		return PopupDispositionNewWindow
	default:
		return PopupDispositionNewForegroundTab
	}
}

func mapCEFJSDialogType(t int) string {
	switch t {
	case 0:
		return "alert"
	case 1:
		return "confirm"
	case 2:
		return "prompt"
	case 3:
		return "beforeunload"
	default:
		return "alert"
	}
}
