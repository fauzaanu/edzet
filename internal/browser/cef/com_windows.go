package cef

import (
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	"edzet/internal/browser/cef/webview2"
	"golang.org/x/sys/windows"
)

// WebView2 callbacks are retained by COM across calls. Keep the closure and
// its vtable rooted in Go until the last native reference is released.
type winHandler struct {
	vtable *[4]uintptr
	refs   atomic.Int32
	invoke func(sender, args uintptr) uintptr
}

var handlers sync.Map
var callbackMethods = [4]uintptr{
	windows.NewCallback(func(h *winHandler, iid *windows.GUID, out **winHandler) uintptr {
		if out == nil {
			return 0x80004003
		}
		*out = nil
		// The caller already receives the exact event interface on registration.
		if iid == nil || *iid != (windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}) {
			return 0x80004002
		}
		*out = h
		h.refs.Add(1)
		return 0
	}),
	windows.NewCallback(func(h *winHandler) uintptr { return uintptr(h.refs.Add(1)) }),
	windows.NewCallback(func(h *winHandler) uintptr { return h.release() }),
	windows.NewCallback(func(h *winHandler, sender, args uintptr) uintptr { return h.invoke(sender, args) }),
}

func newWinHandler(fn func(sender, args uintptr) uintptr) *winHandler {
	h := &winHandler{vtable: &callbackMethods, invoke: fn}
	h.refs.Store(1)
	handlers.Store(h, struct{}{})
	return h
}
func (h *winHandler) release() uintptr {
	n := h.refs.Add(-1)
	if n == 0 {
		handlers.Delete(h)
	}
	return uintptr(n)
}

// winPointer decodes an incoming native pointer, never a Go address.
// WebView2 returns an HRESULT in the same argument slot for async completions.
func winPointer(raw uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&raw)) }
func winString(raw uintptr) string          { return windows.UTF16PtrToString((*uint16)(winPointer(raw))) }

//go:uintptrescapes
func winCall(p webview2.ComProc, args ...uintptr) error {
	hr, _, _ := p.Call(args...)
	if int32(hr) < 0 {
		return fmt.Errorf("WebView2 error 0x%08x", uint32(hr))
	}
	return nil
}

func address[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }
func releaseCOM[T any](p *T) {
	if p != nil {
		(*webview2.Object[webview2.Unknown])(unsafe.Pointer(p)).Vtbl.Release.Call(address(p))
	}
}
func readCOM[T any, U any](p *T, method webview2.ComProc) (U, error) {
	var result U
	err := winCall(method, address(p), uintptr(unsafe.Pointer(&result)))
	return result, err
}
func number[T any](p *T, method webview2.ComProc) int32 {
	n, _ := readCOM[T, int32](p, method)
	return n
}
func property[T any](p *T, method webview2.ComProc) string {
	s, _ := readCOM[T, *uint16](p, method)
	if s == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(s))
	return windows.UTF16PtrToString(s)
}
func setString[T any](p *T, method webview2.ComProc, value string) error {
	s, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return err
	}
	return winCall(method, address(p), uintptr(unsafe.Pointer(s)))
}
func winBool(v bool) uintptr {
	if v {
		return 1
	}
	return 0
}
func listen[T any](p *T, method webview2.ComProc, fn func(sender, args uintptr)) error {
	h := newWinHandler(func(sender, args uintptr) uintptr { fn(sender, args); return 0 })
	defer h.release()
	var token int64
	return winCall(method, address(p), address(h), uintptr(unsafe.Pointer(&token)))
}
func query[T any, U any](p *T, guid string) (*webview2.Object[U], error) {
	id, err := windows.GUIDFromString(guid)
	if err != nil {
		return nil, err
	}
	var out *webview2.Object[U]
	unknown := (*webview2.Object[webview2.Unknown])(unsafe.Pointer(p))
	err = winCall(unknown.Vtbl.QueryInterface, address(p), uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&out)))
	return out, err
}
