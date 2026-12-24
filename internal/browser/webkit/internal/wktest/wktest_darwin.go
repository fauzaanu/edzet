//go:build darwin && cgo

package wktest

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework CoreFoundation -framework Foundation -framework WebKit
#include "wktest_darwin.h"
#include <stdlib.h>
*/
import "C"

import "unsafe"

func InitHeadlessWindow() uintptr {
	return uintptr(C.edzet_wk_test_init_headless())
}

func PumpRunLoopOnce() {
	C.edzet_wk_test_pump_once()
}

func WakeMainRunLoop() {
	C.edzet_wk_test_wake_main()
}

func CleanupHeadlessWindow() {
	C.edzet_wk_test_cleanup_headless()
}

func DefaultStoreHasCookie(cookieName string) bool {
	cName := C.CString(cookieName)
	defer C.free(unsafe.Pointer(cName))
	return C.edzet_wk_test_default_store_has_cookie(cName) != 0
}

func TabCustomUserAgent(tabID string) (string, bool) {
	cTab := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTab))
	var uaBuf [256]C.char
	if C.edzet_wk_test_has_custom_ua(cTab, &uaBuf[0], C.size_t(len(uaBuf))) == 0 {
		return "", false
	}
	return C.GoString(&uaBuf[0]), true
}

func FocusSiblingChatView() bool {
	return C.edzet_wk_test_focus_sibling_chat_view() != 0
}

func SiblingChatViewIsFirstResponder() bool {
	return C.edzet_wk_test_sibling_chat_view_is_first_responder() != 0
}

func SiblingChatViewResignCount() int {
	return int(C.edzet_wk_test_sibling_chat_view_resign_count())
}

func TryFocusTab(tabID string, simulateUserClick bool) bool {
	cTab := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTab))
	sim := C.int(0)
	if simulateUserClick {
		sim = 1
	}
	return C.edzet_wk_test_try_focus_tab(cTab, sim) != 0
}

func TryFocusTabAfterClickAndFollowUp(tabID string) bool {
	cTab := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTab))
	return C.edzet_wk_test_try_focus_tab_after_click_followup(cTab) != 0
}
