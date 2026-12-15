//go:build linux && cgo

package cef

/*
#cgo linux LDFLAGS: -ldl -lpthread
#include <dlfcn.h>
#include <pthread.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

typedef void (*edzet_cef_pump_fn)(void);
typedef void *(*edzet_gtk_new_widget_fn)(void);
typedef void (*edzet_gtk_container_add_fn)(void *container, void *widget);
typedef void (*edzet_gtk_size_fn)(void *widget, int width, int height);
typedef void (*edzet_gtk_vis_fn)(void *widget);
typedef int (*edzet_g_source_func)(void *user_data);
typedef unsigned int (*edzet_g_idle_add_fn)(edzet_g_source_func fn, void *data);

typedef struct {
    void *dl_handle;
    edzet_cef_pump_fn pump_fn;
} edzet_linux_rt_t;

// Dedicated child container handle; never aliases or destroys parent.
typedef struct {
    void *parent;
    void *widget;
    int width;
    int height;
    int visible;
} edzet_linux_child_t;

typedef struct {
    edzet_linux_child_t *child;
    int width;
    int height;
    int visible;
} edzet_linux_gtk_op_t;

static _Atomic int g_linux_modal_depth = 0;
static _Atomic int g_linux_initialized = 0;
static _Atomic(edzet_cef_pump_fn) g_linux_pump = NULL;
static pthread_mutex_t g_linux_pump_lock = PTHREAD_MUTEX_INITIALIZER;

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
    atomic_store(&g_linux_initialized, 0);
    atomic_store(&g_linux_pump, pumpFn);
    return (uintptr_t)rt;
}

static int edzet_linux_is_initialized(void) {
    return atomic_load(&g_linux_initialized);
}

static void edzet_linux_enter_modal(void) {
    atomic_fetch_add(&g_linux_modal_depth, 1);
}

static void edzet_linux_leave_modal(void) {
    if (atomic_fetch_sub(&g_linux_modal_depth, 1) <= 1) {
        atomic_store(&g_linux_modal_depth, 0);
    }
}

static void edzet_linux_unload_runtime(uintptr_t handle) {
    if (handle == 0) return;
    edzet_linux_rt_t *rt = (edzet_linux_rt_t *)handle;
    atomic_store(&g_linux_initialized, 0);
    atomic_store(&g_linux_pump, NULL);
    // Synchronize with any in-flight pump tick before dlclose.
    pthread_mutex_lock(&g_linux_pump_lock);
    pthread_mutex_unlock(&g_linux_pump_lock);
    if (rt->dl_handle) dlclose(rt->dl_handle);
    free(rt);
}

static void edzet_linux_pump_work(void) {
    if (atomic_load(&g_linux_initialized) == 0 || atomic_load(&g_linux_modal_depth) > 0) return;
    pthread_mutex_lock(&g_linux_pump_lock);
    edzet_cef_pump_fn fn = NULL;
    if (atomic_load(&g_linux_initialized) != 0 && atomic_load(&g_linux_modal_depth) == 0) {
        fn = atomic_load(&g_linux_pump);
    }
    if (fn) fn();
    pthread_mutex_unlock(&g_linux_pump_lock);
}

static int edzet_linux_gtk_create_idle(void *data) {
    edzet_linux_gtk_op_t *op = (edzet_linux_gtk_op_t *)data;
    if (!op) return 0;
    edzet_linux_child_t *child = op->child;
    if (child && child->parent) {
        edzet_gtk_new_widget_fn newArea = (edzet_gtk_new_widget_fn)dlsym(RTLD_DEFAULT, "gtk_drawing_area_new");
        edzet_gtk_container_add_fn addFn = (edzet_gtk_container_add_fn)dlsym(RTLD_DEFAULT, "gtk_container_add");
        edzet_gtk_size_fn sizeFn = (edzet_gtk_size_fn)dlsym(RTLD_DEFAULT, "gtk_widget_set_size_request");
        if (newArea) {
            void *w = newArea();
            if (w && w != child->parent) {
                child->widget = w;
                if (sizeFn) sizeFn(w, op->width < 0 ? 0 : op->width, op->height < 0 ? 0 : op->height);
                if (addFn) addFn(child->parent, w);
            }
        }
    }
    free(op);
    return 0; // G_SOURCE_REMOVE
}

static int edzet_linux_gtk_bounds_idle(void *data) {
    edzet_linux_gtk_op_t *op = (edzet_linux_gtk_op_t *)data;
    if (!op) return 0;
    if (op->child && op->child->widget) {
        edzet_gtk_size_fn fn = (edzet_gtk_size_fn)dlsym(RTLD_DEFAULT, "gtk_widget_set_size_request");
        if (fn) fn(op->child->widget, op->width < 0 ? 0 : op->width, op->height < 0 ? 0 : op->height);
    }
    free(op);
    return 0;
}

static int edzet_linux_gtk_vis_idle(void *data) {
    edzet_linux_gtk_op_t *op = (edzet_linux_gtk_op_t *)data;
    if (!op) return 0;
    if (op->child && op->child->widget) {
        edzet_gtk_vis_fn fn = (edzet_gtk_vis_fn)dlsym(RTLD_DEFAULT, op->visible ? "gtk_widget_show" : "gtk_widget_hide");
        if (fn) fn(op->child->widget);
    }
    free(op);
    return 0;
}

static int edzet_linux_gtk_destroy_idle(void *data) {
    edzet_linux_child_t *child = (edzet_linux_child_t *)data;
    if (!child) return 0;
    // Destroy ONLY the dedicated child widget—never child->parent!
    if (child->widget != NULL && child->widget != child->parent) {
        edzet_gtk_vis_fn fn = (edzet_gtk_vis_fn)dlsym(RTLD_DEFAULT, "gtk_widget_destroy");
        if (fn) fn(child->widget);
        child->widget = NULL;
    }
    free(child);
    return 0;
}

static uintptr_t edzet_linux_gtk_create_child(uintptr_t parent, int width, int height) {
    if (parent == 0) return 0;
    edzet_linux_child_t *child = (edzet_linux_child_t *)calloc(1, sizeof(edzet_linux_child_t));
    if (!child) return 0;
    child->parent = (void *)parent;
    child->width = width < 0 ? 0 : width;
    child->height = height < 0 ? 0 : height;

    edzet_g_idle_add_fn idleAdd = (edzet_g_idle_add_fn)dlsym(RTLD_DEFAULT, "g_idle_add");
    if (idleAdd) {
        edzet_linux_gtk_op_t *op = (edzet_linux_gtk_op_t *)calloc(1, sizeof(edzet_linux_gtk_op_t));
        if (op) {
            op->child = child;
            op->width = child->width;
            op->height = child->height;
            idleAdd(edzet_linux_gtk_create_idle, op);
        }
    }
    return (uintptr_t)child;
}

static void edzet_linux_gtk_set_bounds(uintptr_t handle, int width, int height) {
    if (handle == 0) return;
    edzet_g_idle_add_fn idleAdd = (edzet_g_idle_add_fn)dlsym(RTLD_DEFAULT, "g_idle_add");
    if (!idleAdd) return;
    edzet_linux_gtk_op_t *op = (edzet_linux_gtk_op_t *)calloc(1, sizeof(edzet_linux_gtk_op_t));
    if (!op) return;
    op->child = (edzet_linux_child_t *)handle;
    op->width = width < 0 ? 0 : width;
    op->height = height < 0 ? 0 : height;
    idleAdd(edzet_linux_gtk_bounds_idle, op);
}

static void edzet_linux_gtk_set_visible(uintptr_t handle, int visible) {
    if (handle == 0) return;
    edzet_g_idle_add_fn idleAdd = (edzet_g_idle_add_fn)dlsym(RTLD_DEFAULT, "g_idle_add");
    if (!idleAdd) return;
    edzet_linux_gtk_op_t *op = (edzet_linux_gtk_op_t *)calloc(1, sizeof(edzet_linux_gtk_op_t));
    if (!op) return;
    op->child = (edzet_linux_child_t *)handle;
    op->visible = visible ? 1 : 0;
    idleAdd(edzet_linux_gtk_vis_idle, op);
}

static void edzet_linux_gtk_destroy(uintptr_t handle) {
    if (handle == 0) return;
    edzet_linux_child_t *child = (edzet_linux_child_t *)handle;
    edzet_g_idle_add_fn idleAdd = (edzet_g_idle_add_fn)dlsym(RTLD_DEFAULT, "g_idle_add");
    if (idleAdd) {
        idleAdd(edzet_linux_gtk_destroy_idle, child);
        return;
    }
    // No GLib main loop loaded (headless stub): widget was never created.
    free(child);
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
	C.edzet_linux_enter_modal()
}

// LeaveModalLoop decrements the modal-loop nesting guard.
func LeaveModalLoop() {
	if linuxModalDepth.Add(-1) < 0 {
		linuxModalDepth.Store(0)
	}
	C.edzet_linux_leave_modal()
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
		Initialized:   C.edzet_linux_is_initialized() != 0,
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

func (linuxLoader) CreateChildView(parentHandle uintptr, bounds browser.ViewportRect) (uintptr, error) {
	if parentHandle == 0 {
		return 0, nil
	}
	w := C.int(math.Max(0, math.Round(bounds.Width)))
	h := C.int(math.Max(0, math.Round(bounds.Height)))
	return uintptr(C.edzet_linux_gtk_create_child(C.uintptr_t(parentHandle), w, h)), nil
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
