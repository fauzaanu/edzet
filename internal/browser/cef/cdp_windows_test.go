package cef

import (
	"runtime"
	"testing"
	"unsafe"

	"edzet/internal/browser/cef/webview2"
	"golang.org/x/sys/windows"
)

// Exercise the native callback ABI on Windows CI without creating a window
// or requiring a browser installation.
func TestDevToolsCOMCompletionOutlivesSubmission(t *testing.T) {
	var retained *winHandler
	var method, params string
	call := windows.NewCallback(func(_ uintptr, name, arguments *uint16, completion *winHandler) uintptr {
		method = windows.UTF16PtrToString(name)
		params = windows.UTF16PtrToString(arguments)
		webview2.ComProc(completion.vtable[1]).Call(address(completion))
		retained = completion
		return 0
	})
	view := &webview2.ICoreWebView2{Vtbl: &webview2.View{CallDevToolsProtocolMethod: webview2.ComProc(call)}}
	var reply string
	var resultErr error
	err := callDevTools(view, "", "Runtime.evaluate", `{"expression":"document.title"}`, func(value string, err error) {
		reply, resultErr = value, err
	})
	if err != nil || retained == nil || method != "Runtime.evaluate" || params != `{"expression":"document.title"}` {
		t.Fatalf("submission %q %q %v", method, params, err)
	}
	runtime.GC()
	if _, ok := handlers.Load(retained); !ok {
		t.Fatal("native callback released while outstanding")
	}
	result, err := windows.UTF16PtrFromString(`{"value":"Edzet"}`)
	if err != nil {
		t.Fatal(err)
	}
	webview2.ComProc(retained.vtable[3]).Call(address(retained), 0, uintptr(unsafe.Pointer(result)))
	webview2.ComProc(retained.vtable[2]).Call(address(retained))
	if reply != `{"value":"Edzet"}` || resultErr != nil {
		t.Fatalf("completion %q %v", reply, resultErr)
	}
	if _, ok := handlers.Load(retained); ok {
		t.Fatal("native callback leaked after completion")
	}
}
