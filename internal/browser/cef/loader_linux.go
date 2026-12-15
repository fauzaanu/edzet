//go:build linux && cgo

package cef

/*
#cgo linux LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

typedef void (*edzet_cef_pump_fn)(void);
typedef void (*edzet_gtk_size_fn)(void *widget, int width, int height);
typedef void (*edzet_gtk_vis_fn)(void *widget);

typedef struct {
    void *dl_handle;
    edzet_cef_pump_fn pump_fn;
} edzet_linux_rt_t;

static _Atomic int g_linux_modal_depth = 0;
static _Atomic(edzet_cef_pump_fn) g_linux_pump = NULL;

static uintptr_t edzet_linux_load_runtime(const char *path, int *has_init, int *has_pump, char *err_buf, size_t err_len) {
    if (has_init) *has_init = 0;
    if (has_pump) *has_pump = 0;
    dlerror();
    void *dl = dlopen(path, RTLD_LAZY | RTLD_LOCAL);
    if (!dl) {
        const char *msg = dlerror();
        if (err_buf && err_len > 0) {
            snprintf(err_buf, err_len, "dlopen failed: %s", msg ? msg : "unknown error");
        }
        return 0;
    }
    void *initSym = dlsym(dl, "cef_initialize");
    void *verSym = dlsym(dl, "cef_version_info");
    edzet_cef_pump_fn pumpFn = (edzet_cef_pump_fn)dlsym(dl, "cef_do_message_loop_work");
    if (!initSym && !verSym) {
        dlclose(dl);
        if (err_buf && err_len > 0) {
            snprintf(err_buf, err_len, "libcef.so does not export CEF runtime symbols");
        }
        return 0;
    }
    edzet_linux_rt_t *rt = (edzet_linux_rt_t *)calloc(1, sizeof(edzet_linux_rt_t));
    if (!rt) {
        dlclose(dl);
        return 0;
    }
    rt->dl_handle = dl;
    rt->pump_fn = pumpFn;
    if (has_init) *has_init = initSym != NULL ? 1 : 0;
    if (has_pump) *has_pump = pumpFn != NULL ? 1 : 0;
    atomic_store(&g_linux_pump, pumpFn);
    return (uintptr_t)rt;
}

static void edzet_linux_unload_runtime(uintptr_t handle) {
    if (handle == 0) return;
    edzet_linux_rt_t *rt = (edzet_linux_rt_t *)handle;
    atomic_store(&g_linux_pump, NULL);
    if (rt->dl_handle) dlclose(rt->dl_handle);
    free(rt);
}

static void edzet_linux_pump_work(void) {
    if (atomic_load(&g_linux_modal_depth) > 0) return;
    edzet_cef_pump_fn fn = atomic_load(&g_linux_pump);
    if (fn) fn();
}

static void edzet_linux_gtk_set_bounds(uintptr_t widget, int width, int height) {
    if (widget == 0) return;
    edzet_gtk_size_fn fn = (edzet_gtk_size_fn)dlsym(RTLD_DEFAULT, "gtk_widget_set_size_request");
    if (fn) fn((void *)widget, width < 0 ? 0 : width, height < 0 ? 0 : height);
}

static void edzet_linux_gtk_set_visible(uintptr_t widget, int visible) {
    if (widget == 0) return;
    edzet_gtk_vis_fn fn = (edzet_gtk_vis_fn)dlsym(RTLD_DEFAULT, visible ? "gtk_widget_show" : "gtk_widget_hide");
    if (fn) fn((void *)widget);
}

static void edzet_linux_gtk_destroy(uintptr_t widget) {
    if (widget == 0) return;
    edzet_gtk_vis_fn fn = (edzet_gtk_vis_fn)dlsym(RTLD_DEFAULT, "gtk_widget_destroy");
    if (fn) fn((void *)widget);
}
*/
import "C"

import (
	"fmt"
	"math"
	"os"
	"sync/atomic"
	"unsafe"

	"edzet/internal/browser"
	"edzet/internal/model"
)

var linuxModalDepth atomic.Int32

// InstallAppProtocolHook is a macOS-only hook; on Linux it is a no-op.
func InstallAppProtocolHook() error { return nil }

// AppProtocolHookInstalled reports false on Linux.
func AppProtocolHookInstalled() bool { return false }

// EnterModalLoop increments the modal-loop nesting guard.
func EnterModalLoop() {
	linuxModalDepth.Add(1)
	C.atomic_fetch_add(&C.g_linux_modal_depth, 1)
}

// LeaveModalLoop decrements the modal-loop nesting guard.
func LeaveModalLoop() {
	if linuxModalDepth.Add(-1) < 0 {
		linuxModalDepth.Store(0)
	}
	if C.atomic_fetch_sub(&C.g_linux_modal_depth, 1) <= 1 {
		C.atomic_store(&C.g_linux_modal_depth, 0)
	}
}

// ModalLoopDepth returns the current modal-loop nesting depth.
func ModalLoopDepth() int { return int(linuxModalDepth.Load()) }

type linuxLoader struct{}

func newNativeLoader() Loader { return linuxLoader{} }

func (linuxLoader) LoadRuntime(frameworkPath, helperPath string) (*RuntimeHandle, error) {
	if frameworkPath == "" {
		return nil, browser.NewError(browser.ErrEngineNotInstalled, "CEF library path is empty")
	}
	if _, err := os.Stat(frameworkPath); err != nil {
		return nil, browser.NewError(browser.ErrEngineNotInstalled, fmt.Sprintf("libcef.so is not installed at %s", frameworkPath))
	}
	cPath := C.CString(frameworkPath)
	defer C.free(unsafe.Pointer(cPath))

	var hasInit, hasPump C.int
	var errBuf [512]C.char
	handle := C.edzet_linux_load_runtime(cPath, &hasInit, &hasPump, &errBuf[0], C.size_t(len(errBuf)))
	if handle == 0 {
		return nil, browser.NewError(model.ErrUnavailable, "failed to load CEF runtime: "+C.GoString(&errBuf[0]))
	}
	return &RuntimeHandle{
		Handle:        uintptr(handle),
		FrameworkPath: frameworkPath,
		HelperPath:    helperPath,
		HasLoadSymbol: hasInit != 0,
		HasPumpSymbol: hasPump != 0,
	}, nil
}

func (linuxLoader) UnloadRuntime(handle *RuntimeHandle) error {
	if handle == nil || handle.Handle == 0 {
		return nil
	}
	C.edzet_linux_unload_runtime(C.uintptr_t(handle.Handle))
	handle.Handle = 0
	return nil
}

func (linuxLoader) ScheduleMessagePumpWork(_ int64) {
	C.edzet_linux_pump_work()
}

func (linuxLoader) CreateChildView(parentHandle uintptr, _ browser.ViewportRect) (uintptr, error) {
	// GTK container widget creation occurs when embedded inside a GtkContainer;
	// returning parentHandle allows SetChildViewBounds/Visible to target the
	// provided GtkWidget without link-time GTK dependency.
	return parentHandle, nil
}

func (linuxLoader) SetChildViewBounds(childHandle uintptr, bounds browser.ViewportRect) error {
	if childHandle == 0 {
		return nil
	}
	w := C.int(math.Max(0, math.Round(bounds.Width)))
	h := C.int(math.Max(0, math.Round(bounds.Height)))
	C.edzet_linux_gtk_set_bounds(C.uintptr_t(childHandle), w, h)
	return nil
}

func (linuxLoader) SetChildViewVisible(childHandle uintptr, visible bool) error {
	if childHandle == 0 {
		return nil
	}
	v := C.int(0)
	if visible {
		v = 1
	}
	C.edzet_linux_gtk_set_visible(C.uintptr_t(childHandle), v)
	return nil
}

func (linuxLoader) DestroyChildView(childHandle uintptr) error {
	if childHandle == 0 {
		return nil
	}
	C.edzet_linux_gtk_destroy(C.uintptr_t(childHandle))
	return nil
}
