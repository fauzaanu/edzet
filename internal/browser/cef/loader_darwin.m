#import "loader_darwin.h"

#import <Cocoa/Cocoa.h>
#import <dispatch/dispatch.h>
#import <dlfcn.h>
#import <objc/runtime.h>
#import <pthread.h>
#import <stdatomic.h>
#import <stdio.h>
#import <stdlib.h>
#import <string.h>

typedef int (*edzet_cef_load_library_fn)(const char *path);
typedef int (*edzet_cef_unload_library_fn)(void);
typedef void (*edzet_cef_do_message_loop_work_fn)(void);

typedef struct {
    void *dl_handle;
    edzet_cef_load_library_fn load_library;
    edzet_cef_unload_library_fn unload_library;
    edzet_cef_do_message_loop_work_fn do_message_loop_work;
    int called_load_library;
} edzet_cef_runtime_t;

static _Atomic int g_hook_installed = 0;
static _Atomic int g_handling_send_event = 0;
static _Atomic int g_modal_loop_depth = 0;
static _Atomic int g_pump_scheduled = 0;
static _Atomic int g_cef_initialized = 0;
static _Atomic int g_shutting_down = 0;
static _Atomic int g_pump_in_flight = 0;
static _Atomic(edzet_cef_do_message_loop_work_fn) g_active_pump_fn = NULL;
static pthread_mutex_t g_pump_lock = PTHREAD_MUTEX_INITIALIZER;

static BOOL edzet_nsapp_isHandlingSendEvent(id self, SEL _cmd) {
    (void)self;
    (void)_cmd;
    return atomic_load(&g_handling_send_event) != 0 ? YES : NO;
}

static void edzet_nsapp_setHandlingSendEvent(id self, SEL _cmd, BOOL handling) {
    (void)self;
    (void)_cmd;
    atomic_store(&g_handling_send_event, handling ? 1 : 0);
}

static void edzet_nsapp_swizzled_sendEvent(id self, SEL _cmd, NSEvent *event) {
    (void)_cmd;
    int prev = atomic_exchange(&g_handling_send_event, 1);
    @try {
        // After method_exchangeImplementations, calling edzet_swizzled_sendEvent:
        // invokes the original -[NSApplication sendEvent:].
        SEL origSel = @selector(edzet_swizzled_sendEvent:);
        IMP imp = [self methodForSelector:origSel];
        if (imp != NULL) {
            void (*origSendEvent)(id, SEL, NSEvent *) = (void (*)(id, SEL, NSEvent *))imp;
            origSendEvent(self, origSel, event);
        }
    } @finally {
        atomic_store(&g_handling_send_event, prev);
    }
}

int edzet_cef_install_app_protocol_hook(void) {
    static dispatch_once_t onceToken;
    static int installResult = 0;

    dispatch_once(&onceToken, ^{
        // Lookup NSApplication class metadata only—never call sharedApplication
        // here so headless startup and unit tests never connect to WindowServer.
        Class appClass = [NSApplication class];
        if (appClass == Nil) {
            installResult = -1;
            return;
        }

        SEL isHandlingSel = @selector(isHandlingSendEvent);
        if (!class_respondsToSelector(appClass, isHandlingSel)) {
            class_addMethod(appClass, isHandlingSel, (IMP)edzet_nsapp_isHandlingSendEvent, "B@:");
        }

        SEL setHandlingSel = @selector(setHandlingSendEvent:);
        if (!class_respondsToSelector(appClass, setHandlingSel)) {
            class_addMethod(appClass, setHandlingSel, (IMP)edzet_nsapp_setHandlingSendEvent, "v@:B");
        }

        SEL sendEventSel = @selector(sendEvent:);
        SEL swizzledSel = @selector(edzet_swizzled_sendEvent:);
        Method origMethod = class_getInstanceMethod(appClass, sendEventSel);
        if (origMethod != NULL) {
            if (class_addMethod(appClass, swizzledSel, (IMP)edzet_nsapp_swizzled_sendEvent, method_getTypeEncoding(origMethod))) {
                Method swizzledMethod = class_getInstanceMethod(appClass, swizzledSel);
                if (swizzledMethod != NULL) {
                    method_exchangeImplementations(origMethod, swizzledMethod);
                }
            }
        }

        atomic_store(&g_hook_installed, 1);
        installResult = 0;
    });

    return installResult;
}

int edzet_cef_app_protocol_hook_installed(void) {
    return atomic_load(&g_hook_installed);
}

int edzet_cef_is_handling_send_event(void) {
    return atomic_load(&g_handling_send_event);
}

void edzet_cef_set_handling_send_event(int handling) {
    atomic_store(&g_handling_send_event, handling ? 1 : 0);
}

uintptr_t edzet_cef_load_runtime(const char *framework_path,
                                 int *has_load_symbol,
                                 int *has_pump_symbol,
                                 char *err_buf,
                                 size_t err_buf_len) {
    if (has_load_symbol != NULL) {
        *has_load_symbol = 0;
    }
    if (has_pump_symbol != NULL) {
        *has_pump_symbol = 0;
    }
    if (framework_path == NULL || framework_path[0] == '\0') {
        if (err_buf != NULL && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "framework path is empty");
        }
        return 0;
    }

    dlerror(); // Clear any prior dlerror state.
    void *dl = dlopen(framework_path, RTLD_LAZY | RTLD_LOCAL | RTLD_FIRST);
    if (dl == NULL) {
        const char *dlerr = dlerror();
        if (err_buf != NULL && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "dlopen failed: %s", dlerr != NULL ? dlerr : "unknown error");
        }
        return 0;
    }

    edzet_cef_load_library_fn loadFn = (edzet_cef_load_library_fn)dlsym(dl, "cef_load_library");
    edzet_cef_unload_library_fn unloadFn = (edzet_cef_unload_library_fn)dlsym(dl, "cef_unload_library");
    edzet_cef_do_message_loop_work_fn pumpFn = (edzet_cef_do_message_loop_work_fn)dlsym(dl, "cef_do_message_loop_work");
    void *initSym = dlsym(dl, "cef_initialize");
    void *verSym = dlsym(dl, "cef_version_info");

    if (loadFn == NULL && initSym == NULL && verSym == NULL) {
        dlclose(dl);
        if (err_buf != NULL && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "library does not export CEF runtime symbols");
        }
        return 0;
    }

    edzet_cef_runtime_t *rt = (edzet_cef_runtime_t *)calloc(1, sizeof(edzet_cef_runtime_t));
    if (rt == NULL) {
        dlclose(dl);
        if (err_buf != NULL && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "out of memory allocating runtime handle");
        }
        return 0;
    }

    rt->dl_handle = dl;
    rt->load_library = loadFn;
    rt->unload_library = unloadFn;
    rt->do_message_loop_work = pumpFn;

    if (loadFn != NULL) {
        int ok = loadFn(framework_path);
        if (ok == 0) {
            dlclose(dl);
            free(rt);
            if (err_buf != NULL && err_buf_len > 0) {
                snprintf(err_buf, err_buf_len, "cef_load_library returned failure");
            }
            return 0;
        }
        rt->called_load_library = 1;
    }

    if (has_load_symbol != NULL) {
        *has_load_symbol = (loadFn != NULL || initSym != NULL) ? 1 : 0;
    }
    if (has_pump_symbol != NULL) {
        *has_pump_symbol = pumpFn != NULL ? 1 : 0;
    }
    // Keep g_cef_initialized == 0 until a real cef_initialize() call succeeds.
    atomic_store(&g_cef_initialized, 0);
    atomic_store(&g_active_pump_fn, pumpFn);
    return (uintptr_t)rt;
}

void edzet_cef_set_initialized(int initialized) {
    atomic_store(&g_cef_initialized, initialized ? 1 : 0);
}

int edzet_cef_is_initialized(void) {
    return atomic_load(&g_cef_initialized);
}

void edzet_cef_set_shutting_down(int shutting_down) {
    atomic_store(&g_shutting_down, shutting_down ? 1 : 0);
}

int edzet_cef_is_shutting_down(void) {
    return atomic_load(&g_shutting_down);
}

void *edzet_cef_runtime_dl_handle(uintptr_t handle) {
    if (handle == 0) {
        return NULL;
    }
    edzet_cef_runtime_t *rt = (edzet_cef_runtime_t *)handle;
    return rt->dl_handle;
}

int edzet_cef_probe_core_symbols(uintptr_t handle, char *missing_buf, size_t missing_buf_len) {
    if (missing_buf != NULL && missing_buf_len > 0) {
        missing_buf[0] = '\0';
    }
    void *dl = edzet_cef_runtime_dl_handle(handle);
    if (dl == NULL) {
        if (missing_buf != NULL && missing_buf_len > 0) {
            snprintf(missing_buf, missing_buf_len, "null dl handle");
        }
        return -1;
    }
    static const char *const kRequired[] = {
        "cef_api_hash",
        "cef_initialize",
        "cef_shutdown",
        "cef_do_message_loop_work",
        "cef_browser_host_create_browser",
        "cef_request_context_get_global_context",
        "cef_request_context_create_context",
        "cef_string_utf8_to_utf16",
        "cef_string_utf16_to_utf8",
        "cef_string_utf16_clear",
        "cef_string_utf8_clear",
        "cef_string_userfree_utf16_free",
        "cef_string_list_size",
        "cef_string_list_value",
    };
    size_t count = sizeof(kRequired) / sizeof(kRequired[0]);
    for (size_t i = 0; i < count; i++) {
        if (dlsym(dl, kRequired[i]) == NULL) {
            if (missing_buf != NULL && missing_buf_len > 0) {
                snprintf(missing_buf, missing_buf_len, "%s", kRequired[i]);
            }
            return -1;
        }
    }
    return 0;
}

void edzet_cef_unload_runtime(uintptr_t handle) {
    if (handle == 0) {
        return;
    }
    edzet_cef_runtime_t *rt = (edzet_cef_runtime_t *)handle;
    // Prevent any new or queued main-queue pump tick from touching the dylib.
    atomic_store(&g_cef_initialized, 0);
    atomic_store(&g_active_pump_fn, NULL);
    atomic_store(&g_pump_scheduled, 0);

    // Wait for any in-flight cef_do_message_loop_work() invocation to finish
    // before unmapping the framework with dlclose. Avoid self-deadlock if
    // called re-entrantly on the main thread during a pump tick.
    if (![NSThread isMainThread] || atomic_load(&g_pump_in_flight) == 0) {
        pthread_mutex_lock(&g_pump_lock);
        pthread_mutex_unlock(&g_pump_lock);
    }

    if (rt->called_load_library && rt->unload_library != NULL) {
        rt->unload_library();
    }
    if (rt->dl_handle != NULL) {
        dlclose(rt->dl_handle);
    }
    free(rt);
}

static void edzet_cef_pump_tick(void) {
    atomic_store(&g_pump_scheduled, 0);
    if (atomic_load(&g_cef_initialized) == 0 || atomic_load(&g_modal_loop_depth) > 0) {
        return;
    }
    pthread_mutex_lock(&g_pump_lock);
    edzet_cef_do_message_loop_work_fn pumpFn = NULL;
    if (atomic_load(&g_cef_initialized) != 0 && atomic_load(&g_modal_loop_depth) == 0) {
        pumpFn = atomic_load(&g_active_pump_fn);
    }
    if (pumpFn != NULL) {
        atomic_fetch_add(&g_pump_in_flight, 1);
        pumpFn();
        atomic_fetch_sub(&g_pump_in_flight, 1);
    }
    pthread_mutex_unlock(&g_pump_lock);
}

void edzet_cef_schedule_message_pump_work(int64_t delay_ms) {
    if (atomic_load(&g_cef_initialized) == 0 || atomic_load(&g_active_pump_fn) == NULL) {
        return;
    }
    if (atomic_load(&g_modal_loop_depth) > 0) {
        return;
    }
    if (delay_ms < 0) {
        delay_ms = 0;
    }
    if (delay_ms == 0) {
        if (atomic_exchange(&g_pump_scheduled, 1) != 0) {
            return;
        }
        dispatch_async(dispatch_get_main_queue(), ^{
            edzet_cef_pump_tick();
        });
        return;
    }
    dispatch_time_t when = dispatch_time(DISPATCH_TIME_NOW, delay_ms * NSEC_PER_MSEC);
    dispatch_after(when, dispatch_get_main_queue(), ^{
        edzet_cef_pump_tick();
    });
}

void edzet_cef_enter_modal_loop(void) {
    atomic_fetch_add(&g_modal_loop_depth, 1);
}

void edzet_cef_leave_modal_loop(void) {
    int prev = atomic_fetch_sub(&g_modal_loop_depth, 1);
    if (prev <= 1) {
        if (prev <= 0) {
            atomic_store(&g_modal_loop_depth, 0);
        }
        // Resume external message pump work once modal nesting unwinds.
        edzet_cef_schedule_message_pump_work(0);
    }
}

int edzet_cef_modal_loop_depth(void) {
    return atomic_load(&g_modal_loop_depth);
}

static void edzet_run_on_main_sync(dispatch_block_t block) {
    if ([NSThread isMainThread]) {
        block();
    } else if (atomic_load(&g_shutting_down) != 0) {
        // Avoid deadlocking when Wails OnShutdown is waiting on the main thread.
        dispatch_async(dispatch_get_main_queue(), block);
    } else {
        dispatch_sync(dispatch_get_main_queue(), block);
    }
}

static void edzet_run_on_main_async(dispatch_block_t block) {
    if ([NSThread isMainThread]) {
        block();
    } else {
        dispatch_async(dispatch_get_main_queue(), block);
    }
}

double edzet_cef_flip_y(double parent_height, int parent_is_flipped, double y, double height) {
    if (height < 0) {
        height = 0;
    }
    if (parent_is_flipped != 0) {
        return y;
    }
    return parent_height - y - height;
}

static NSRect edzet_cef_frame_in_parent(NSView *parent, double x, double y, double width, double height) {
    if (width < 0) {
        width = 0;
    }
    if (height < 0) {
        height = 0;
    }
    double flippedY = y;
    if (parent != nil) {
        NSRect parentBounds = [parent bounds];
        flippedY = edzet_cef_flip_y(parentBounds.size.height, [parent isFlipped] ? 1 : 0, y, height);
    }
    return NSMakeRect(x, flippedY, width, height);
}

uintptr_t edzet_cef_create_child_view(uintptr_t parent_nsview,
                                      double x, double y,
                                      double width, double height) {
    if (parent_nsview == 0 || atomic_load(&g_shutting_down) != 0) {
        return 0;
    }
    if (width < 0) {
        width = 0;
    }
    if (height < 0) {
        height = 0;
    }
    __block uintptr_t retained = 0;
    edzet_run_on_main_sync(^{
        NSView *parent = (__bridge NSView *)(void *)parent_nsview;
        NSRect frame = edzet_cef_frame_in_parent(parent, x, y, width, height);
        NSView *child = [[NSView alloc] initWithFrame:frame];
        [child setWantsLayer:YES];
        [child setAutoresizingMask:NSViewNotSizable];
        [parent addSubview:child];
        retained = (uintptr_t)CFBridgingRetain(child);
    });
    return retained;
}

void edzet_cef_set_child_view_bounds(uintptr_t child_nsview,
                                     double x, double y,
                                     double width, double height) {
    if (child_nsview == 0) {
        return;
    }
    if (width < 0) {
        width = 0;
    }
    if (height < 0) {
        height = 0;
    }
    edzet_run_on_main_async(^{
        NSView *child = (__bridge NSView *)(void *)child_nsview;
        NSView *parent = [child superview];
        [child setFrame:edzet_cef_frame_in_parent(parent, x, y, width, height)];
    });
}

void edzet_cef_set_child_view_visible(uintptr_t child_nsview, int visible) {
    if (child_nsview == 0) {
        return;
    }
    edzet_run_on_main_async(^{
        NSView *child = (__bridge NSView *)(void *)child_nsview;
        [child setHidden:(visible == 0 ? YES : NO)];
    });
}

void edzet_cef_destroy_child_view(uintptr_t child_nsview) {
    if (child_nsview == 0) {
        return;
    }
    // Always dispatch asynchronously off-main-thread during teardown so
    // Wails OnShutdown cannot deadlock waiting on the main queue.
    edzet_run_on_main_async(^{
        NSView *child = (NSView *)CFBridgingRelease((void *)child_nsview);
        [child removeFromSuperview];
    });
}
