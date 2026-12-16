package cef

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"
	"unsafe"

	wv "edzet/internal/browser/cef/webview2"
	"golang.org/x/sys/windows"
)

// Register confinement before the first navigation. Use the newer filter
// that covers worker requests too. A missing interface must fail closed.
func (t *windowsTab) configure(a *apartment) error {
	v, x, cb := t.view, t.extra, a.cb
	settings, err := readCOM[wv.ICoreWebView2, *wv.Object[wv.Settings]](v, v.Vtbl.GetSettings)
	if err != nil {
		return err
	}
	defer releaseCOM(settings)
	for _, method := range []wv.ComProc{settings.Vtbl.PutIsWebMessageEnabled, settings.Vtbl.PutAreHostObjectsAllowed, settings.Vtbl.PutAreDefaultScriptDialogsEnabled, settings.Vtbl.PutAreDevToolsEnabled} {
		if err := winCall(method, address(settings), 0); err != nil {
			return err
		}
	}
	star, _ := windows.UTF16PtrFromString("*")
	if err := winCall(x.Vtbl.AddWebResourceRequestedFilterWithRequestSourceKinds, address(x), uintptr(unsafe.Pointer(star)), 0, 0xffffffff); err != nil {
		return err
	}
	status := func(_, _ uintptr) {
		cb.OnLoadingStateChange(t.id, t.loading, number(v, v.Vtbl.GetCanGoBack) != 0, number(v, v.Vtbl.GetCanGoForward) != 0)
	}
	navigation := func(main bool) func(uintptr, uintptr) {
		return func(_, raw uintptr) {
			n := (*wv.Object[wv.Navigation])(winPointer(raw))
			url := property(n, n.Vtbl.GetURI)
			if cb.OnBeforeBrowse(t.id, url, main, number(n, n.Vtbl.GetIsUserInitiated) != 0, number(n, n.Vtbl.GetIsRedirected) != 0) {
				_ = winCall(n.Vtbl.PutCancel, raw, 1)
				return
			}
			if main {
				t.loading = true
				status(0, 0)
			}
		}
	}
	for _, event := range []struct {
		method wv.ComProc
		fn     func(uintptr, uintptr)
	}{
		{v.Vtbl.AddNavigationStarting, navigation(true)},
		{v.Vtbl.AddFrameNavigationStarting, navigation(false)},
		{v.Vtbl.AddWebResourceRequested, func(_, raw uintptr) { t.filter(a, (*wv.Object[wv.Resource])(winPointer(raw))) }},
		{v.Vtbl.AddSourceChanged, func(_, _ uintptr) {
			if url := property(v, v.Vtbl.GetSource); url != "" {
				cb.OnAddressChange(t.id, url)
			}
		}},
		{v.Vtbl.AddDocumentTitleChanged, func(_, _ uintptr) { cb.OnTitleChange(t.id, property(v, v.Vtbl.GetDocumentTitle)) }},
		{v.Vtbl.AddHistoryChanged, status},
		{v.Vtbl.AddNavigationCompleted, func(_, raw uintptr) {
			n := (*wv.Object[wv.Completion])(winPointer(raw))
			t.loading = false
			status(0, 0)
			if code := number(n, n.Vtbl.GetWebErrorStatus); number(n, n.Vtbl.GetIsSuccess) == 0 && code != 14 {
				cb.OnLoadError(t.id, int(code), fmt.Sprintf("WebView2 could not load this page (error %d).", code), "")
			}
		}},
		{v.Vtbl.AddNewWindowRequested, func(_, raw uintptr) {
			p := (*wv.Object[wv.Popup])(winPointer(raw))
			_ = winCall(p.Vtbl.PutHandled, raw, 1)
			cb.OnBeforePopup(t.id, property(p, p.Vtbl.GetURI), PopupDispositionNewWindow, number(p, p.Vtbl.GetIsUserInitiated) != 0)
		}},
		{v.Vtbl.AddPermissionRequested, func(_, raw uintptr) {
			p := (*wv.Object[wv.Permission])(winPointer(raw))
			_ = winCall(p.Vtbl.PutState, raw, 2) // COREWEBVIEW2_PERMISSION_STATE_DENY
		}},
		{v.Vtbl.AddProcessFailed, func(_, _ uintptr) { cb.OnRenderProcessTerminated(t.id, 0, 0, "WebView2 stopped. Reload this page.") }},
		{v.Vtbl.AddScriptDialogOpening, func(_, raw uintptr) { t.startDialog(cb, (*wv.Object[wv.Dialog])(winPointer(raw))) }},
	} {
		if err := listen(v, event.method, event.fn); err != nil {
			return err
		}
	}
	if err := listen(x, x.Vtbl.AddLaunchingExternalURIScheme, func(_, raw uintptr) {
		e := (*wv.Object[wv.ExternalURI])(winPointer(raw))
		_ = winCall(e.Vtbl.PutCancel, raw, 1)
	}); err != nil {
		return err
	}
	if err := listen(x, x.Vtbl.AddFaviconChanged, func(_, _ uintptr) {
		cb.OnFaviconChange(t.id, property(x, x.Vtbl.GetFaviconURI))
	}); err != nil {
		return err
	}
	return listen(x, x.Vtbl.AddDownloadStarting, func(_, raw uintptr) { t.download(cb, (*wv.Object[wv.Download])(winPointer(raw))) })
}

func (t *windowsTab) filter(a *apartment, e *wv.Object[wv.Resource]) {
	r, err := readCOM[wv.Object[wv.Resource], *wv.Object[wv.Request]](e, e.Vtbl.GetRequest)
	if err == nil && r != nil {
		defer releaseCOM(r)
		types := [...]string{"other", "document", "stylesheet", "image", "media", "font", "script", "xmlhttprequest", "xmlhttprequest", "media", "other", "websocket", "other", "other", "ping"}
		i := number(e, e.Vtbl.GetResourceContext)
		if i < 0 || int(i) >= len(types) {
			i = 0
		}
		if !a.cb.OnBeforeResourceLoad(t.id, property(r, r.Vtbl.GetURI), types[i]) {
			return
		}
	}
	reason, _ := windows.UTF16PtrFromString("Blocked")
	headers, _ := windows.UTF16PtrFromString("Content-Length: 0\r\n")
	var response *wv.Object[wv.Unknown]
	err = winCall(a.env.Vtbl.CreateWebResourceResponse, address(a.env), 0, 403, uintptr(unsafe.Pointer(reason)), uintptr(unsafe.Pointer(headers)), uintptr(unsafe.Pointer(&response)))
	if err == nil && response != nil {
		defer releaseCOM(response)
		if winCall(e.Vtbl.PutResponse, address(e), address(response)) == nil {
			return
		}
	}
	_ = winCall(t.view.Vtbl.Stop, address(t.view))
}

func (t *windowsTab) download(cb LiveCallbacks, d *wv.Object[wv.Download]) {
	// Cancel by default. Only accept paths that Edzet reserved in the vault.
	_ = winCall(d.Vtbl.PutCancel, address(d), 1)
	op, err := readCOM[wv.Object[wv.Download], *wv.Object[wv.Operation]](d, d.Vtbl.GetDownloadOperation)
	if err != nil || op == nil {
		return
	}
	defer releaseCOM(op)
	url := property(op, op.Vtbl.GetURI)
	path, ok := cb.OnBeforeDownload(t.id, url, url, filepath.Base(property(d, d.Vtbl.GetResultFilePath)), property(op, op.Vtbl.GetMimeType))
	if !ok {
		return
	}
	if setString(d, d.Vtbl.PutResultFilePath, path) != nil || winCall(d.Vtbl.PutHandled, address(d), 1) != nil ||
		listen(op, op.Vtbl.AddStateChanged, func(raw, _ uintptr) {
			active := (*wv.Object[wv.Operation])(winPointer(raw))
			state := number(active, active.Vtbl.GetState)
			if state == 0 {
				return
			}
			label := "interrupted"
			if state == 2 {
				label = "complete"
			}
			size, _ := readCOM[wv.Object[wv.Operation], int64](active, active.Vtbl.GetBytesReceived)
			cb.OnDownloadUpdated(t.id, path, label, size)
		}) != nil || winCall(d.Vtbl.PutCancel, address(d), 0) != nil {
		cb.OnDownloadUpdated(t.id, path, "canceled", 0)
	}
}

func (t *windowsTab) startDialog(cb LiveCallbacks, d *wv.Object[wv.Dialog]) {
	kinds := [...]string{"alert", "confirm", "prompt", "beforeunload"}
	kind := number(d, d.Vtbl.GetKind)
	if t.dialog != nil || kind < 0 || int(kind) >= len(kinds) {
		return
	}
	def, err := readCOM[wv.Object[wv.Dialog], *wv.Object[wv.Deferral]](d, d.Vtbl.GetDeferral)
	if err != nil || def == nil {
		return
	}
	d.Vtbl.AddRef.Call(address(d))
	t.dialog, t.deferral = d, def
	cb.OnJSDialog(t.id, property(d, d.Vtbl.GetURI), kinds[kind], property(d, d.Vtbl.GetMessage), property(d, d.Vtbl.GetDefaultText))
}
func (t *windowsTab) finishDialog(accept bool, value string) error {
	d, def := t.dialog, t.deferral
	if d == nil {
		return nil
	}
	t.dialog, t.deferral = nil, nil
	defer releaseCOM(d)
	defer releaseCOM(def)
	defer def.Vtbl.Complete.Call(address(def))
	if !accept {
		return nil
	}
	if number(d, d.Vtbl.GetKind) == 2 {
		if err := setString(d, d.Vtbl.PutResultText, value); err != nil {
			return err
		}
	}
	return winCall(d.Vtbl.Accept, address(d))
}
func (l *windowsLoader) ResolveJSDialogLiveTab(id string, accept bool, value string) error {
	a := l.sta.Load()
	return l.withTab(id, func(t *windowsTab) error {
		err := t.finishDialog(accept, value)
		a.cb.OnDialogClosed(id)
		return err
	})
}

func (l *windowsLoader) FindLiveTab(id, query string, forward, matchCase, next bool) error {
	a := l.sta.Load()
	return l.withView(id, func(v *wv.ICoreWebView2) error {
		q, _ := json.Marshal(query)
		script := fmt.Sprintf(`(() => {
			const query = %s, matchCase = %t, backwards = %t
			const selection = window.getSelection()
			if (!%t) selection?.removeAllRanges()
			if (!window.find(query, matchCase, backwards, true) || !selection?.rangeCount) return [0,0]
			const fold = s => matchCase ? s : s.toLowerCase()
			const count = s => fold(s).split(fold(query)).length - 1
			const range = selection.getRangeAt(0).cloneRange()
			range.setStart(document.body, 0)
			const total = Math.max(1, count(document.body.innerText))
			return [total, Math.min(total, Math.max(1, count(range.toString())))]
		})()`, q, matchCase, !forward, next)
		return runScript(v, script, func(value string) {
			var match [2]int
			_ = json.Unmarshal([]byte(value), &match)
			a.cb.OnFindResult(id, match[0], match[1], true)
		})
	})
}
func (l *windowsLoader) StopFindLiveTab(id string, clear bool) error {
	if !clear {
		return nil
	}
	return l.withView(id, func(v *wv.ICoreWebView2) error {
		return runScript(v, "window.getSelection()?.removeAllRanges()", func(string) {})
	})
}
func runScript(v *wv.ICoreWebView2, script string, done func(string)) error {
	s, err := windows.UTF16PtrFromString(script)
	if err != nil {
		return err
	}
	h := newWinHandler(func(hr, result uintptr) uintptr {
		if int32(hr) >= 0 {
			done(winString(result))
		}
		return 0
	})
	defer h.release()
	return winCall(v.Vtbl.ExecuteScript, address(v), uintptr(unsafe.Pointer(s)), address(h))
}
func (l *windowsLoader) ClearProfileLive(_ string) error {
	a := l.sta.Load()
	done := make(chan error, 1)
	err := a.dispatch(func() error {
		if a.profile == nil {
			return errors.New("Open a browser tab before clearing browsing data")
		}
		h := newWinHandler(func(hr, _ uintptr) uintptr {
			if int32(hr) < 0 {
				done <- fmt.Errorf("clear WebView2 browsing data: 0x%08x", uint32(hr))
			} else {
				done <- nil
			}
			return 0
		})
		defer h.release()
		return winCall(a.profile.Vtbl.ClearBrowsingDataAll, address(a.profile), address(h))
	})
	if err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	case <-a.done:
		return errStopped
	case <-time.After(startupTimeout):
		return errors.New("clearing WebView2 browsing data timed out")
	}
}
