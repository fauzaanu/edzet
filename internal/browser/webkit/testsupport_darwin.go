//go:build darwin && cgo

package webkit

/*
#include "testsupport_darwin.h"
#include <stdlib.h>
*/
import "C"

import "unsafe"

func testInitHeadlessWindow() uintptr {
	return uintptr(C.edzet_wk_test_init_headless())
}

func testPumpRunLoopOnce() {
	C.edzet_wk_test_pump_once()
}

func testWakeMainRunLoop() {
	C.edzet_wk_test_wake_main()
}

func testCleanupHeadlessWindow() {
	C.edzet_wk_test_cleanup_headless()
}

func testDefaultStoreHasCookie(cookieName string) bool {
	cName := C.CString(cookieName)
	defer C.free(unsafe.Pointer(cName))
	return C.edzet_wk_test_default_store_has_cookie(cName) != 0
}

func testTabCustomUserAgent(tabID string) (string, bool) {
	cTab := C.CString(tabID)
	defer C.free(unsafe.Pointer(cTab))
	var uaBuf [256]C.char
	if C.edzet_wk_test_has_custom_ua(cTab, &uaBuf[0], C.size_t(len(uaBuf))) == 0 {
		return "", false
	}
	return C.GoString(&uaBuf[0]), true
}
