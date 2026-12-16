package cef

import (
	"context"
	"syscall"
	"unsafe"

	"edzet/internal/browser/cdp"
	"edzet/internal/browser/cef/webview2"

	"golang.org/x/sys/windows"
)

// WebView2.h, ICoreWebView2_11 and ICoreWebView2DevToolsProtocolEventReceivedEventArgs2.
// Each inherits the preceding version's methods in its COM vtable.
const (
	iidCDPView11 = "{0be78e56-c193-4051-b943-23b460c08bdb}"
	iidCDPArgs2  = "{2dc4959d-1494-4393-95ba-bea4cb9ebd1b}"
)

type cdpView11 struct {
	webview2.View
	_              [38]webview2.ComProc
	callForSession webview2.ComProc
}

type cdpEventReceiver struct {
	webview2.Unknown
	add, remove webview2.ComProc
}

type cdpEventArgs struct {
	webview2.Unknown
	params webview2.ComProc
}

type cdpEventArgs2 struct {
	cdpEventArgs
	sessionID webview2.ComProc
}

type cdpSubscription struct {
	receiver *webview2.Object[cdpEventReceiver]
	token    int64
}

// dialCDP binds directly to one tab. No DevTools socket, HTTP discovery,
// shell webview or page-injected messaging is involved.
func (l *windowsLoader) dialCDP(ctx context.Context, tabID string) (cdp.Transport, error) {
	var subs []cdpSubscription
	transport := cdp.NewNativeTransport(func(ctx context.Context, sid, method, params string, reply func(string, error)) error {
		return l.withView(tabID, func(view *webview2.ICoreWebView2) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return callDevTools(view, sid, method, params, reply)
		})
	}, func() error {
		return l.dispatch(func() error {
			for _, sub := range subs {
				ptr := address(sub.receiver)
				// EventRegistrationToken is passed by value on x64 and ARM64.
				_ = winCall(sub.receiver.Vtbl.remove, ptr, uintptr(sub.token))
				releaseCOM(sub.receiver)
			}
			subs = nil
			return nil
		})
	})
	err := l.withView(tabID, func(view *webview2.ICoreWebView2) error {
		for _, method := range cdp.PageEventNames() {
			if err := ctx.Err(); err != nil {
				return err
			}
			sub, err := subscribeDevTools(view, method, transport)
			if err != nil {
				return err
			}
			subs = append(subs, sub)
		}
		return nil
	})
	if err != nil {
		_ = transport.Close()
		return nil, err
	}
	return transport, nil
}

func callDevTools(view *webview2.ICoreWebView2, sid, method, params string, reply func(string, error)) error {
	name, err := windows.UTF16PtrFromString(method)
	if err != nil {
		return err
	}
	body, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return err
	}
	handler := newWinHandler(func(hr, result uintptr) uintptr {
		if int32(hr) < 0 {
			reply("", syscall.Errno(uint32(hr)))
		} else {
			reply(winString(result), nil)
		}
		return 0
	})
	defer handler.release()
	if sid == "" {
		return winCall(view.Vtbl.CallDevToolsProtocolMethod, address(view),
			uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(body)), address(handler))
	}
	session, err := windows.UTF16PtrFromString(sid)
	if err != nil {
		return err
	}
	child, err := query[webview2.ICoreWebView2, cdpView11](view, iidCDPView11)
	if err != nil {
		return err
	}
	defer releaseCOM(child)
	return winCall(child.Vtbl.callForSession, address(child), uintptr(unsafe.Pointer(session)),
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(body)), address(handler))
}

func subscribeDevTools(view *webview2.ICoreWebView2, method string, transport *cdp.NativeTransport) (cdpSubscription, error) {
	name, err := windows.UTF16PtrFromString(method)
	if err != nil {
		return cdpSubscription{}, err
	}
	var sub cdpSubscription
	if err := winCall(view.Vtbl.GetDevToolsProtocolEventReceiver, address(view), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&sub.receiver))); err != nil {
		return cdpSubscription{}, err
	}
	handler := newWinHandler(func(_, raw uintptr) uintptr {
		if raw == 0 {
			return 0
		}
		args := (*webview2.Object[cdpEventArgs])(winPointer(raw))
		params := property(args, args.Vtbl.params)
		if params == "" {
			return 0
		}
		var sid string
		if extended, err := query[webview2.Object[cdpEventArgs], cdpEventArgs2](args, iidCDPArgs2); err == nil {
			defer releaseCOM(extended)
			sid = property(extended, extended.Vtbl.sessionID)
		}
		transport.Event(sid, method, params)
		return 0
	})
	defer handler.release()
	if err := winCall(sub.receiver.Vtbl.add, address(sub.receiver), address(handler), uintptr(unsafe.Pointer(&sub.token))); err != nil {
		releaseCOM(sub.receiver)
		return cdpSubscription{}, err
	}
	return sub, nil
}
