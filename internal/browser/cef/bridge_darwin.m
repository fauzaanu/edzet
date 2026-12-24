// Live macOS arm64 CEF 156 C-API bridge with zero link-time CEF dependency.
// Every CEF C-API entry point is resolved dynamically via dlsym from the
// dlopen handle created by loader_darwin.m.

#define CEF_API_VERSION 15600

#import "bridge_darwin.h"
#import "loader_darwin.h"
#import "page_host_darwin.h"

#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#import <dispatch/dispatch.h>
#import <dlfcn.h>
#import <math.h>
#import <objc/runtime.h>
#import <pthread.h>
#import <stdatomic.h>
#import <stdio.h>
#import <stdlib.h>
#import <string.h>
#import <strings.h>

#include "include/capi/cef_app_capi.h"
#include "include/capi/cef_browser_capi.h"
#include "include/capi/cef_browser_process_handler_capi.h"
#include "include/capi/cef_client_capi.h"
#include "include/capi/cef_command_line_capi.h"
#include "include/capi/cef_context_menu_handler_capi.h"
#include "include/capi/cef_display_handler_capi.h"
#include "include/capi/cef_download_handler_capi.h"
#include "include/capi/cef_find_handler_capi.h"
#include "include/capi/cef_focus_handler_capi.h"
#include "include/capi/cef_frame_capi.h"
#include "include/capi/cef_jsdialog_handler_capi.h"
#include "include/capi/cef_life_span_handler_capi.h"
#include "include/capi/cef_load_handler_capi.h"
#include "include/capi/cef_menu_model_capi.h"
#include "include/capi/cef_request_context_capi.h"
#include "include/capi/cef_request_handler_capi.h"
#include "include/capi/cef_resource_request_handler_capi.h"
#include "include/cef_api_hash.h"
#include "include/cef_version.h"

_Static_assert(CEF_API_VERSION == CEF_API_VERSION_LAST,
               "bridge_darwin.m CEF_API_VERSION must match CEF_API_VERSION_LAST");

// ---------------------------------------------------------------------------
// Dynamically resolved CEF C-API function table
// ---------------------------------------------------------------------------

typedef const char *(*pfn_cef_api_hash)(int version, int entry);
typedef int (*pfn_cef_initialize)(const cef_main_args_t *args,
                                  const struct _cef_settings_t *settings,
                                  cef_app_t *application,
                                  void *windows_sandbox_info);
typedef void (*pfn_cef_shutdown)(void);
typedef void (*pfn_cef_do_message_loop_work)(void);
typedef int (*pfn_cef_browser_host_create_browser)(
    const cef_window_info_t *windowInfo,
    struct _cef_client_t *client,
    const cef_string_t *url,
    const struct _cef_browser_settings_t *settings,
    struct _cef_dictionary_value_t *extra_info,
    struct _cef_request_context_t *request_context);
typedef cef_request_context_t *(*pfn_cef_request_context_get_global_context)(void);
typedef cef_request_context_t *(*pfn_cef_request_context_create_context)(
    const struct _cef_request_context_settings_t *settings,
    struct _cef_request_context_handler_t *handler);
typedef int (*pfn_cef_string_utf8_to_utf16)(const char *src,
                                            size_t src_len,
                                            cef_string_utf16_t *output);
typedef int (*pfn_cef_string_utf16_to_utf8)(const char16_t *src,
                                            size_t src_len,
                                            cef_string_utf8_t *output);
typedef void (*pfn_cef_string_utf16_clear)(cef_string_utf16_t *str);
typedef void (*pfn_cef_string_utf8_clear)(cef_string_utf8_t *str);
typedef void (*pfn_cef_string_userfree_utf16_free)(cef_string_userfree_utf16_t str);
typedef size_t (*pfn_cef_string_list_size)(cef_string_list_t list);
typedef int (*pfn_cef_string_list_value)(cef_string_list_t list,
                                         size_t index,
                                         cef_string_t *value);

typedef struct {
    pfn_cef_api_hash api_hash;
    pfn_cef_initialize initialize;
    pfn_cef_shutdown shutdown;
    pfn_cef_do_message_loop_work do_message_loop_work;
    pfn_cef_browser_host_create_browser create_browser;
    pfn_cef_request_context_get_global_context get_global_request_context;
    pfn_cef_request_context_create_context create_request_context;
    pfn_cef_string_utf8_to_utf16 utf8_to_utf16;
    pfn_cef_string_utf16_to_utf8 utf16_to_utf8;
    pfn_cef_string_utf16_clear utf16_clear;
    pfn_cef_string_utf8_clear utf8_clear;
    pfn_cef_string_userfree_utf16_free userfree_utf16_free;
    pfn_cef_string_list_size string_list_size;
    pfn_cef_string_list_value string_list_value;
} edzet_cef_api_t;

// ---------------------------------------------------------------------------
// Internal bridge state: tabs, request contexts, fallback periodic pump
// ---------------------------------------------------------------------------

typedef struct edzet_tab_slot_s {
    char tab_id[96];
    char profile_id[96];
    cef_browser_t *browser;               // retained CEF browser ref
    cef_jsdialog_callback_t *js_callback; // retained pending JS dialog callback
    uintptr_t view_handle;                // unowned NSView* from get_window_handle()
    double chrome[EDZET_CHROME_VALUES];
    double x;
    double y;
    double width;
    double height;
    int visible;
    int geometry_pending; // One main-queue block consumes the latest slot under g_bridge_lock.
    int closing;
    struct edzet_tab_slot_s *next;
} edzet_tab_slot_t;

typedef struct edzet_rc_slot_s {
    char profile_id[96];
    cef_request_context_t *context; // retained CEF RequestContext ref
    struct edzet_rc_slot_s *next;
} edzet_rc_slot_t;

static pthread_mutex_t g_bridge_lock = PTHREAD_MUTEX_INITIALIZER;
static edzet_cef_api_t g_api;
static int g_bridge_ready = 0;
static int g_remote_debug_port = 0;
static _Atomic int g_live_tab_count = 0;
static edzet_tab_slot_t *g_tabs = NULL;
static edzet_rc_slot_t *g_contexts = NULL;
static dispatch_source_t g_fallback_pump_timer = nil;

// ---------------------------------------------------------------------------
// Main-thread dispatch & string helpers
// ---------------------------------------------------------------------------

static void edzet_bridge_main_sync(dispatch_block_t block) {
    if ([NSThread isMainThread]) {
        block();
    } else if (edzet_cef_is_shutting_down() != 0) {
        dispatch_async(dispatch_get_main_queue(), block);
    } else {
        dispatch_sync(dispatch_get_main_queue(), block);
    }
}

static void edzet_bridge_main_async(dispatch_block_t block) {
    if ([NSThread isMainThread]) {
        block();
    } else {
        dispatch_async(dispatch_get_main_queue(), block);
    }
}

static void edzet_cef_str_from_utf8(const char *src, cef_string_t *dst) {
    memset(dst, 0, sizeof(*dst));
    if (src != NULL && src[0] != '\0' && g_api.utf8_to_utf16 != NULL) {
        g_api.utf8_to_utf16(src, strlen(src), dst);
    }
}

static void edzet_cef_str_clear(cef_string_t *str) {
    if (str != NULL && g_api.utf16_clear != NULL) {
        g_api.utf16_clear(str);
    }
}

// Converts a cef_string_t* into a newly allocated NUL-terminated UTF-8 string
// owned by the caller (free with free()). Always returns non-NULL ("" if empty).
static char *edzet_utf8_from_cef_str(const cef_string_t *src) {
    if (src == NULL || src->str == NULL || src->length == 0 || g_api.utf16_to_utf8 == NULL) {
        char *empty = (char *)calloc(1, 1);
        return empty;
    }
    cef_string_utf8_t u8;
    memset(&u8, 0, sizeof(u8));
    g_api.utf16_to_utf8(src->str, src->length, &u8);
    char *out = (char *)malloc(u8.length + 1);
    if (out != NULL) {
        if (u8.str != NULL && u8.length > 0) {
            memcpy(out, u8.str, u8.length);
        }
        out[u8.length] = '\0';
    }
    if (g_api.utf8_clear != NULL) {
        g_api.utf8_clear(&u8);
    }
    return out != NULL ? out : (char *)calloc(1, 1);
}

static void edzet_copy_str(char *dst, size_t dst_len, const char *src) {
    if (dst == NULL || dst_len == 0) {
        return;
    }
    if (src == NULL) {
        dst[0] = '\0';
        return;
    }
    snprintf(dst, dst_len, "%s", src);
}

// ---------------------------------------------------------------------------
// Generic atomic refcount helpers for client-side CEF structs
// ---------------------------------------------------------------------------

// Each client wrapper struct places its CEF struct as the first member and
// `_Atomic int ref_count` inside the struct, initialized via this macro.

#define EDZET_IMPL_REFCOUNT(TYPE, CEF_FIELD)                                            \
    static void CEF_CALLBACK TYPE##_add_ref(cef_base_ref_counted_t *self) {             \
        TYPE *obj = (TYPE *)self;                                                       \
        atomic_fetch_add_explicit(&obj->ref_count, 1, memory_order_relaxed);            \
    }                                                                                   \
    static int CEF_CALLBACK TYPE##_release(cef_base_ref_counted_t *self) {              \
        TYPE *obj = (TYPE *)self;                                                       \
        int prev = atomic_fetch_sub_explicit(&obj->ref_count, 1, memory_order_acq_rel); \
        if (prev == 1) {                                                                \
            free(obj);                                                                  \
            return 1;                                                                   \
        }                                                                               \
        return 0;                                                                       \
    }                                                                                   \
    static int CEF_CALLBACK TYPE##_has_one_ref(cef_base_ref_counted_t *self) {          \
        TYPE *obj = (TYPE *)self;                                                       \
        return atomic_load_explicit(&obj->ref_count, memory_order_acquire) == 1 ? 1 : 0;\
    }                                                                                   \
    static int CEF_CALLBACK TYPE##_has_at_least_one_ref(cef_base_ref_counted_t *self) { \
        TYPE *obj = (TYPE *)self;                                                       \
        return atomic_load_explicit(&obj->ref_count, memory_order_acquire) >= 1 ? 1 : 0;\
    }                                                                                   \
    static void TYPE##_init_base(TYPE *obj) {                                           \
        obj->CEF_FIELD.base.size = sizeof(obj->CEF_FIELD);                              \
        obj->CEF_FIELD.base.add_ref = TYPE##_add_ref;                                   \
        obj->CEF_FIELD.base.release = TYPE##_release;                                   \
        obj->CEF_FIELD.base.has_one_ref = TYPE##_has_one_ref;                           \
        obj->CEF_FIELD.base.has_at_least_one_ref = TYPE##_has_at_least_one_ref;         \
        atomic_init(&obj->ref_count, 1);                                                \
    }

static void edzet_release_cef_obj(void *obj) {
    if (obj != NULL) {
        cef_base_ref_counted_t *base = (cef_base_ref_counted_t *)obj;
        if (base->release != NULL) {
            base->release(base);
        }
    }
}

// ---------------------------------------------------------------------------
// Tab slot lookup helpers (caller holds g_bridge_lock)
// ---------------------------------------------------------------------------

static edzet_tab_slot_t *edzet_find_tab_locked(const char *tab_id) {
    if (tab_id == NULL) {
        return NULL;
    }
    for (edzet_tab_slot_t *cur = g_tabs; cur != NULL; cur = cur->next) {
        if (strcmp(cur->tab_id, tab_id) == 0) {
            return cur;
        }
    }
    return NULL;
}

static void edzet_remove_tab_locked(const char *tab_id) {
    edzet_tab_slot_t **pp = &g_tabs;
    while (*pp != NULL) {
        if (strcmp((*pp)->tab_id, tab_id) == 0) {
            edzet_tab_slot_t *dead = *pp;
            *pp = dead->next;
            if (dead->js_callback != NULL) {
                edzet_release_cef_obj(dead->js_callback);
                dead->js_callback = NULL;
            }
            if (dead->browser != NULL) {
                edzet_release_cef_obj(dead->browser);
                dead->browser = NULL;
            }
            free(dead);
            return;
        }
        pp = &((*pp)->next);
    }
}

static cef_browser_t *edzet_retain_browser(const char *tab_id) {
    pthread_mutex_lock(&g_bridge_lock);
    edzet_tab_slot_t *slot = edzet_find_tab_locked(tab_id);
    cef_browser_t *br = NULL;
    if (slot != NULL && slot->browser != NULL) {
        br = slot->browser;
        br->base.add_ref(&br->base);
    }
    pthread_mutex_unlock(&g_bridge_lock);
    return br;
}

static NSRect edzet_compute_view_frame(NSView *parent, double x, double y, double width, double height) {
    if (width < 0) width = 0;
    if (height < 0) height = 0;
    double flippedY = y;
    if (parent != nil) {
        NSRect pb = [parent bounds];
        flippedY = edzet_cef_flip_y(pb.size.height, [parent isFlipped] ? 1 : 0, y, height);
    }
    return NSMakeRect(x, flippedY, width, height);
}

static void edzet_sync_tab_geometry_on_main(NSString *tabID) {
    if (tabID == nil) {
        return;
    }
    uintptr_t vh = 0;
    cef_browser_t *br = NULL;
    double x = 0, y = 0, w = 0, ht = 0;
    double chrome[EDZET_CHROME_VALUES] = {0};
    int vis = 0;
    int closing = 0;

    pthread_mutex_lock(&g_bridge_lock);
    edzet_tab_slot_t *slot = edzet_find_tab_locked([tabID UTF8String]);
    if (slot != NULL) {
        slot->geometry_pending = 0;
        closing = slot->closing;
        vh = slot->view_handle;
        x = slot->x;
        y = slot->y;
        w = slot->width;
        ht = slot->height;
        memcpy(chrome, slot->chrome, sizeof(chrome));
        vis = slot->visible;
        if (!closing && slot->browser != NULL) {
            br = slot->browser;
            br->base.add_ref(&br->base);
        }
    }
    pthread_mutex_unlock(&g_bridge_lock);

    if (!closing && vh != 0) {
        NSView *child = (__bridge NSView *)(void *)vh;
        EdzetPageHost *host = (EdzetPageHost *)child.superview;
        if ([host isKindOfClass:EdzetPageHost.class] && host.superview) {
            NSRect frame = edzet_compute_view_frame(host.superview, x, y, w, ht);
            BOOL showing = vis && host.hidden;
            [host applyFrame:frame child:child visible:vis chrome:chrome];
            if (showing) {
                edzet_cef_schedule_message_pump_work(0);
                edzet_cef_schedule_message_pump_work(16);
            }
        }
    }
    if (br != NULL) {
        edzet_release_cef_obj(br);
    }
}

// ---------------------------------------------------------------------------
// CEF BrowserProcessHandler & App
// ---------------------------------------------------------------------------

typedef struct {
    cef_browser_process_handler_t handler;
    _Atomic int ref_count;
} edzet_bph_t;

EDZET_IMPL_REFCOUNT(edzet_bph_t, handler)

static void CEF_CALLBACK edzet_bph_on_schedule_message_pump_work(
    struct _cef_browser_process_handler_t *self,
    int64_t delay_ms) {
    (void)self;
    edzet_cef_schedule_message_pump_work(delay_ms);
}

static edzet_bph_t *edzet_bph_create(void) {
    edzet_bph_t *bph = (edzet_bph_t *)calloc(1, sizeof(edzet_bph_t));
    if (bph == NULL) {
        return NULL;
    }
    edzet_bph_t_init_base(bph);
    bph->handler.on_schedule_message_pump_work = edzet_bph_on_schedule_message_pump_work;
    return bph;
}

typedef struct {
    cef_app_t app;
    _Atomic int ref_count;
    edzet_bph_t *bph;
    int remote_debug_port;
} edzet_app_t;

static void CEF_CALLBACK edzet_app_add_ref(cef_base_ref_counted_t *self) {
    edzet_app_t *obj = (edzet_app_t *)self;
    atomic_fetch_add_explicit(&obj->ref_count, 1, memory_order_relaxed);
}

static int CEF_CALLBACK edzet_app_release(cef_base_ref_counted_t *self) {
    edzet_app_t *obj = (edzet_app_t *)self;
    int prev = atomic_fetch_sub_explicit(&obj->ref_count, 1, memory_order_acq_rel);
    if (prev == 1) {
        if (obj->bph != NULL) {
            edzet_release_cef_obj(&obj->bph->handler);
            obj->bph = NULL;
        }
        free(obj);
        return 1;
    }
    return 0;
}

static int CEF_CALLBACK edzet_app_has_one_ref(cef_base_ref_counted_t *self) {
    edzet_app_t *obj = (edzet_app_t *)self;
    return atomic_load_explicit(&obj->ref_count, memory_order_acquire) == 1 ? 1 : 0;
}

static int CEF_CALLBACK edzet_app_has_at_least_one_ref(cef_base_ref_counted_t *self) {
    edzet_app_t *obj = (edzet_app_t *)self;
    return atomic_load_explicit(&obj->ref_count, memory_order_acquire) >= 1 ? 1 : 0;
}

static void edzet_append_switch(cef_command_line_t *cmd, const char *name, const char *value) {
    if (cmd == NULL || name == NULL) {
        return;
    }
    cef_string_t s_name;
    edzet_cef_str_from_utf8(name, &s_name);
    if (value != NULL) {
        cef_string_t s_val;
        edzet_cef_str_from_utf8(value, &s_val);
        cmd->append_switch_with_value(cmd, &s_name, &s_val);
        edzet_cef_str_clear(&s_val);
    } else {
        cmd->append_switch(cmd, &s_name);
    }
    edzet_cef_str_clear(&s_name);
}

static void CEF_CALLBACK edzet_app_on_before_command_line_processing(
    struct _cef_app_t *self,
    const cef_string_t *process_type,
    struct _cef_command_line_t *command_line) {
    edzet_app_t *app = (edzet_app_t *)self;
    if (command_line == NULL) {
        return;
    }
    // Only apply browser-process flags when process_type is empty (main browser process).
    if (process_type == NULL || process_type->length == 0) {
        if (app->remote_debug_port > 0) {
            char origin_buf[128];
            snprintf(origin_buf, sizeof(origin_buf), "http://127.0.0.1:%d", app->remote_debug_port);
            edzet_append_switch(command_line, "remote-allow-origins", origin_buf);
            edzet_append_switch(command_line, "remote-debugging-address", "127.0.0.1");
        }
        edzet_append_switch(command_line, "disable-blink-features", "AutomationControlled");
        edzet_append_switch(command_line, "enable-smooth-scrolling", NULL);
        // Prevent macOS Keychain failure & profile error dialog on ad-hoc signed builds
        // while cookies, localStorage, and IndexedDB still persist to disk.
        edzet_append_switch(command_line, "use-mock-keychain", NULL);
        // Suppress macOS notification permission banner and first-run prompts on launch.
        edzet_append_switch(command_line, "disable-notifications", NULL);
        edzet_append_switch(command_line, "no-first-run", NULL);
        edzet_append_switch(command_line, "no-default-browser-check", NULL);
        // Ensure Metal GPU acceleration stays enabled on macOS (never pass disable-gpu).
    }
    edzet_release_cef_obj(command_line);
}

static struct _cef_browser_process_handler_t *CEF_CALLBACK edzet_app_get_bph(
    struct _cef_app_t *self) {
    edzet_app_t *app = (edzet_app_t *)self;
    if (app->bph == NULL) {
        return NULL;
    }
    app->bph->handler.base.add_ref(&app->bph->handler.base);
    return &app->bph->handler;
}

static edzet_app_t *edzet_app_create(int remote_debug_port) {
    edzet_app_t *app = (edzet_app_t *)calloc(1, sizeof(edzet_app_t));
    if (app == NULL) {
        return NULL;
    }
    app->app.base.size = sizeof(cef_app_t);
    app->app.base.add_ref = edzet_app_add_ref;
    app->app.base.release = edzet_app_release;
    app->app.base.has_one_ref = edzet_app_has_one_ref;
    app->app.base.has_at_least_one_ref = edzet_app_has_at_least_one_ref;
    atomic_init(&app->ref_count, 1);
    app->remote_debug_port = remote_debug_port;
    app->bph = edzet_bph_create();
    app->app.on_before_command_line_processing = edzet_app_on_before_command_line_processing;
    app->app.get_browser_process_handler = edzet_app_get_bph;
    return app;
}

// ---------------------------------------------------------------------------
// Per-tab CEF Handlers: LifeSpan, Display, Load, Request, ResourceRequest,
// Find, JSDialog, and Client
// ---------------------------------------------------------------------------

// --- LifeSpanHandler ---
typedef struct {
    cef_life_span_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
} edzet_life_span_handler_t;

EDZET_IMPL_REFCOUNT(edzet_life_span_handler_t, handler)

static int CEF_CALLBACK edzet_lsh_on_before_popup(
    struct _cef_life_span_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_frame_t *frame,
    int popup_id,
    const cef_string_t *target_url,
    const cef_string_t *target_frame_name,
    cef_window_open_disposition_t target_disposition,
    int user_gesture,
    const cef_popup_features_t *popupFeatures,
    struct _cef_window_info_t *windowInfo,
    struct _cef_client_t **client,
    struct _cef_browser_settings_t *settings,
    struct _cef_dictionary_value_t **extra_info,
    int *no_javascript_access) {
    (void)popup_id;
    (void)target_frame_name;
    (void)popupFeatures;
    (void)client;
    (void)settings;
    (void)extra_info;
    (void)no_javascript_access;

    edzet_life_span_handler_t *h = (edzet_life_span_handler_t *)self;
    char *url_utf8 = edzet_utf8_from_cef_str(target_url);

    int cancel = edzetGoOnBeforePopup(h->tab_id, url_utf8, (int)target_disposition, user_gesture);
    free(url_utf8);

    if (cancel == 0 && windowInfo != NULL) {
        // Allow OAuth popup cleanly in Alloy style sharing parent RequestContext.
        windowInfo->runtime_style = CEF_RUNTIME_STYLE_ALLOY;
    }

    edzet_release_cef_obj(frame);
    edzet_release_cef_obj(browser);
    return cancel != 0 ? 1 : 0;
}

static void CEF_CALLBACK edzet_lsh_on_after_created(
    struct _cef_life_span_handler_t *self,
    struct _cef_browser_t *browser) {
    edzet_life_span_handler_t *h = (edzet_life_span_handler_t *)self;
    if (browser == NULL) {
        return;
    }

    // Popups created via allowed OAuth window.open reuse the opener client;
    // do not overwrite the opener tab's browser handle when browser->is_popup().
    if (browser->is_popup != NULL && browser->is_popup(browser)) {
        edzet_release_cef_obj(browser);
        return;
    }

    int browser_id = browser->get_identifier != NULL ? browser->get_identifier(browser) : 0;
    uintptr_t view_handle = 0;
    cef_browser_host_t *host = browser->get_host != NULL ? browser->get_host(browser) : NULL;
    if (host != NULL) {
        if (host->get_window_handle != NULL) {
            view_handle = (uintptr_t)host->get_window_handle(host);
        }
        edzet_release_cef_obj(host);
    }

    int stored = 0;
    pthread_mutex_lock(&g_bridge_lock);
    edzet_tab_slot_t *slot = edzet_find_tab_locked(h->tab_id);
    if (slot != NULL) {
        if (slot->browser != NULL) {
            edzet_release_cef_obj(slot->browser);
        }
        // Retain transferred reference from on_after_created.
        slot->browser = browser;
        slot->view_handle = view_handle;
        stored = 1;
    }
    pthread_mutex_unlock(&g_bridge_lock);

    if (!stored) {
        // Tab was closed before creation completed: close browser immediately.
        cef_browser_host_t *h2 = browser->get_host != NULL ? browser->get_host(browser) : NULL;
        if (h2 != NULL) {
            h2->close_browser(h2, 1);
            edzet_release_cef_obj(h2);
        }
        edzet_release_cef_obj(browser);
        return;
    }

    atomic_fetch_add(&g_live_tab_count, 1);
    if (view_handle != 0) {
        edzet_sync_tab_geometry_on_main([NSString stringWithUTF8String:h->tab_id]);
    }
    edzetGoOnAfterCreated(h->tab_id, browser_id, view_handle);
}

static int CEF_CALLBACK edzet_lsh_do_close(
    struct _cef_life_span_handler_t *self,
    struct _cef_browser_t *browser) {
    (void)self;
    if (browser == NULL) {
        return 0;
    }
    // For standalone OAuth popups, let CEF close the popup NSWindow normally.
    if (browser->is_popup != NULL && browser->is_popup(browser)) {
        edzet_release_cef_obj(browser);
        return 0;
    }
    // For embedded child-view tabs inside Wails's NSWindow, remove ONLY the
    // browser's child NSView and return 1 so CEF does NOT send performClose:
    // to Wails's main application window.
    cef_browser_host_t *host = browser->get_host != NULL ? browser->get_host(browser) : NULL;
    if (host != NULL) {
        cef_window_handle_t vh = host->get_window_handle != NULL ? host->get_window_handle(host) : NULL;
        if (vh != NULL) {
            NSView *view = (__bridge NSView *)vh;
            NSView *container = view.superview;
            [view removeFromSuperview];
            if ([container isKindOfClass:EdzetPageHost.class]) [container removeFromSuperview];
        }
        edzet_release_cef_obj(host);
    }
    edzet_release_cef_obj(browser);
    return 1;
}

static void CEF_CALLBACK edzet_lsh_on_before_close(
    struct _cef_life_span_handler_t *self,
    struct _cef_browser_t *browser) {
    edzet_life_span_handler_t *h = (edzet_life_span_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    edzet_release_cef_obj(browser);
    if (is_popup) {
        return;
    }

    int had_tab = 0;
    pthread_mutex_lock(&g_bridge_lock);
    edzet_tab_slot_t *slot = edzet_find_tab_locked(h->tab_id);
    if (slot != NULL) {
        had_tab = 1;
        edzet_remove_tab_locked(h->tab_id);
    }
    pthread_mutex_unlock(&g_bridge_lock);

    if (had_tab) {
        int prev = atomic_fetch_sub(&g_live_tab_count, 1);
        if (prev <= 1) {
            atomic_store(&g_live_tab_count, 0);
        }
        edzetGoOnBeforeClose(h->tab_id);
    }
}

// --- DisplayHandler ---
typedef struct {
    cef_display_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
} edzet_display_handler_t;

EDZET_IMPL_REFCOUNT(edzet_display_handler_t, handler)

static void CEF_CALLBACK edzet_dh_on_address_change(
    struct _cef_display_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_frame_t *frame,
    const cef_string_t *url) {
    edzet_display_handler_t *h = (edzet_display_handler_t *)self;
    int is_main = (frame != NULL && frame->is_main != NULL && frame->is_main(frame));
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (is_main && !is_popup) {
        char *u = edzet_utf8_from_cef_str(url);
        edzetGoOnAddressChange(h->tab_id, u);
        free(u);
    }
    edzet_release_cef_obj(frame);
    edzet_release_cef_obj(browser);
}

static void CEF_CALLBACK edzet_dh_on_title_change(
    struct _cef_display_handler_t *self,
    struct _cef_browser_t *browser,
    const cef_string_t *title) {
    edzet_display_handler_t *h = (edzet_display_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup) {
        char *t = edzet_utf8_from_cef_str(title);
        edzetGoOnTitleChange(h->tab_id, t);
        free(t);
    }
    edzet_release_cef_obj(browser);
}

static void CEF_CALLBACK edzet_dh_on_favicon_urlchange(
    struct _cef_display_handler_t *self,
    struct _cef_browser_t *browser,
    cef_string_list_t icon_urls) {
    edzet_display_handler_t *h = (edzet_display_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup) {
        if (icon_urls != NULL && g_api.string_list_size != NULL && g_api.string_list_value != NULL) {
            size_t count = g_api.string_list_size(icon_urls);
            if (count > 0) {
                cef_string_t first;
                memset(&first, 0, sizeof(first));
                if (g_api.string_list_value(icon_urls, 0, &first)) {
                    char *u = edzet_utf8_from_cef_str(&first);
                    edzetGoOnFaviconChange(h->tab_id, u);
                    free(u);
                    edzet_cef_str_clear(&first);
                }
            } else {
                edzetGoOnFaviconChange(h->tab_id, "");
            }
        } else {
            edzetGoOnFaviconChange(h->tab_id, "");
        }
    }
    edzet_release_cef_obj(browser);
}

static void CEF_CALLBACK edzet_dh_on_fullscreen_mode_change(
    struct _cef_display_handler_t *self,
    struct _cef_browser_t *browser,
    int fullscreen) {
    edzet_display_handler_t *h = (edzet_display_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup) {
        edzetGoOnFullscreenChange(h->tab_id, fullscreen ? 1 : 0);
    }
    edzet_release_cef_obj(browser);
}

// --- LoadHandler ---
typedef struct {
    cef_load_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
} edzet_load_handler_t;

EDZET_IMPL_REFCOUNT(edzet_load_handler_t, handler)

static void CEF_CALLBACK edzet_lh_on_loading_state_change(
    struct _cef_load_handler_t *self,
    struct _cef_browser_t *browser,
    int isLoading,
    int canGoBack,
    int canGoForward) {
    edzet_load_handler_t *h = (edzet_load_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup) {
        edzetGoOnLoadingStateChange(h->tab_id, isLoading ? 1 : 0, canGoBack ? 1 : 0, canGoForward ? 1 : 0);
    }
    edzet_release_cef_obj(browser);
}

static void CEF_CALLBACK edzet_lh_on_load_error(
    struct _cef_load_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_frame_t *frame,
    cef_errorcode_t errorCode,
    const cef_string_t *errorText,
    const cef_string_t *failedUrl) {
    edzet_load_handler_t *h = (edzet_load_handler_t *)self;
    int is_main = (frame != NULL && frame->is_main != NULL && frame->is_main(frame));
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (is_main && !is_popup && errorCode != ERR_ABORTED) {
        char *txt = edzet_utf8_from_cef_str(errorText);
        char *url = edzet_utf8_from_cef_str(failedUrl);
        edzetGoOnLoadError(h->tab_id, (int)errorCode, txt, url);
        free(txt);
        free(url);
    }
    edzet_release_cef_obj(frame);
    edzet_release_cef_obj(browser);
}

// --- ResourceRequestHandler ---
typedef struct {
    cef_resource_request_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
} edzet_resource_request_handler_t;

EDZET_IMPL_REFCOUNT(edzet_resource_request_handler_t, handler)

static const char *edzet_resource_type_str(cef_resource_type_t rt) {
    switch (rt) {
    case RT_MAIN_FRAME:
        return "main_frame";
    case RT_SUB_FRAME:
        return "subdocument";
    case RT_STYLESHEET:
        return "stylesheet";
    case RT_SCRIPT:
        return "script";
    case RT_IMAGE:
        return "image";
    case RT_FONT_RESOURCE:
        return "font";
    case RT_MEDIA:
        return "media";
    case RT_XHR:
        return "xhr";
    case RT_PING:
        return "ping";
    default:
        return "other";
    }
}

static cef_return_value_t CEF_CALLBACK edzet_rrh_on_before_resource_load(
    struct _cef_resource_request_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_frame_t *frame,
    struct _cef_request_t *request,
    struct _cef_callback_t *callback) {
    edzet_resource_request_handler_t *h = (edzet_resource_request_handler_t *)self;
    int cancel = 0;
    if (request != NULL && request->get_url != NULL) {
        cef_string_userfree_t u16 = request->get_url(request);
        if (u16 != NULL) {
            char *u8 = edzet_utf8_from_cef_str(u16);
            cef_resource_type_t rt = RT_SUB_RESOURCE;
            if (request->get_resource_type != NULL) {
                rt = request->get_resource_type(request);
            }
            const char *rt_str = edzet_resource_type_str(rt);
            cancel = edzetGoOnBeforeResourceLoad(h->tab_id, u8, (char *)rt_str);
            free(u8);
            if (g_api.userfree_utf16_free != NULL) {
                g_api.userfree_utf16_free(u16);
            }
        }
    }
    edzet_release_cef_obj(callback);
    edzet_release_cef_obj(request);
    edzet_release_cef_obj(frame);
    edzet_release_cef_obj(browser);
    return cancel != 0 ? RV_CANCEL : RV_CONTINUE;
}

// --- RequestHandler ---
typedef struct {
    cef_request_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
    edzet_resource_request_handler_t *rrh;
} edzet_request_handler_t;

static void CEF_CALLBACK edzet_rh_add_ref(cef_base_ref_counted_t *self) {
    edzet_request_handler_t *obj = (edzet_request_handler_t *)self;
    atomic_fetch_add_explicit(&obj->ref_count, 1, memory_order_relaxed);
}

static int CEF_CALLBACK edzet_rh_release(cef_base_ref_counted_t *self) {
    edzet_request_handler_t *obj = (edzet_request_handler_t *)self;
    int prev = atomic_fetch_sub_explicit(&obj->ref_count, 1, memory_order_acq_rel);
    if (prev == 1) {
        if (obj->rrh != NULL) {
            edzet_release_cef_obj(&obj->rrh->handler);
            obj->rrh = NULL;
        }
        free(obj);
        return 1;
    }
    return 0;
}

static int CEF_CALLBACK edzet_rh_has_one_ref(cef_base_ref_counted_t *self) {
    edzet_request_handler_t *obj = (edzet_request_handler_t *)self;
    return atomic_load_explicit(&obj->ref_count, memory_order_acquire) == 1 ? 1 : 0;
}

static int CEF_CALLBACK edzet_rh_has_at_least_one_ref(cef_base_ref_counted_t *self) {
    edzet_request_handler_t *obj = (edzet_request_handler_t *)self;
    return atomic_load_explicit(&obj->ref_count, memory_order_acquire) >= 1 ? 1 : 0;
}

static int CEF_CALLBACK edzet_rh_on_before_browse(
    struct _cef_request_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_frame_t *frame,
    struct _cef_request_t *request,
    int user_gesture,
    int is_redirect) {
    edzet_request_handler_t *h = (edzet_request_handler_t *)self;
    int is_main = (frame != NULL && frame->is_main != NULL && frame->is_main(frame));
    int cancel = 0;
    if (request != NULL && request->get_url != NULL) {
        cef_string_userfree_t u16 = request->get_url(request);
        if (u16 != NULL) {
            char *u8 = edzet_utf8_from_cef_str(u16);
            cancel = edzetGoOnBeforeBrowse(h->tab_id, u8, is_main ? 1 : 0, user_gesture ? 1 : 0, is_redirect ? 1 : 0);
            free(u8);
            if (g_api.userfree_utf16_free != NULL) {
                g_api.userfree_utf16_free(u16);
            }
        }
    }
    edzet_release_cef_obj(request);
    edzet_release_cef_obj(frame);
    edzet_release_cef_obj(browser);
    return cancel != 0 ? 1 : 0;
}

static struct _cef_resource_request_handler_t *CEF_CALLBACK edzet_rh_get_rrh(
    struct _cef_request_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_frame_t *frame,
    struct _cef_request_t *request,
    int is_navigation,
    int is_download,
    const cef_string_t *request_initiator,
    int *disable_default_handling) {
    (void)is_navigation;
    (void)is_download;
    (void)request_initiator;
    (void)disable_default_handling;

    edzet_request_handler_t *h = (edzet_request_handler_t *)self;
    edzet_release_cef_obj(request);
    edzet_release_cef_obj(frame);
    edzet_release_cef_obj(browser);
    if (h->rrh == NULL) {
        return NULL;
    }
    h->rrh->handler.base.add_ref(&h->rrh->handler.base);
    return &h->rrh->handler;
}

static void CEF_CALLBACK edzet_rh_on_render_process_terminated(
    struct _cef_request_handler_t *self,
    struct _cef_browser_t *browser,
    cef_termination_status_t status,
    int error_code,
    const cef_string_t *error_string) {
    edzet_request_handler_t *h = (edzet_request_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup) {
        char *err = edzet_utf8_from_cef_str(error_string);
        edzetGoOnRenderProcessTerminated(h->tab_id, (int)status, error_code, err);
        free(err);
    }
    edzet_release_cef_obj(browser);
}

// --- FindHandler ---
typedef struct {
    cef_find_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
} edzet_find_handler_t;

EDZET_IMPL_REFCOUNT(edzet_find_handler_t, handler)

static void CEF_CALLBACK edzet_fh_on_find_result(
    struct _cef_find_handler_t *self,
    struct _cef_browser_t *browser,
    int identifier,
    int count,
    const cef_rect_t *selectionRect,
    int activeMatchOrdinal,
    int finalUpdate) {
    (void)identifier;
    (void)selectionRect;
    edzet_find_handler_t *h = (edzet_find_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup) {
        edzetGoOnFindResult(h->tab_id, count, activeMatchOrdinal, finalUpdate ? 1 : 0);
    }
    edzet_release_cef_obj(browser);
}

// --- JSDialogHandler ---
typedef struct {
    cef_jsdialog_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
} edzet_jsdialog_handler_t;

EDZET_IMPL_REFCOUNT(edzet_jsdialog_handler_t, handler)

static int CEF_CALLBACK edzet_jsh_on_jsdialog(
    struct _cef_jsdialog_handler_t *self,
    struct _cef_browser_t *browser,
    const cef_string_t *origin_url,
    cef_jsdialog_type_t dialog_type,
    const cef_string_t *message_text,
    const cef_string_t *default_prompt_text,
    struct _cef_jsdialog_callback_t *callback,
    int *suppress_message) {
    edzet_jsdialog_handler_t *h = (edzet_jsdialog_handler_t *)self;
    if (suppress_message != NULL) {
        *suppress_message = 0;
    }

    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup && callback != NULL) {
        // Store retained callback so edzet_browser_dialog / HandleDialog can
        // resolve it programmatically, while returning 0 would run CEF's native
        // dialog. To allow BOTH normal human dialogs AND agent resolution via
        // HandleDialog, we hold a ref for agent resolution and let native UI
        // handle it unless resolved; note: CEF's callback must be invoked
        // exclusively by either CEF (return 0) or us (return 1).
        // Returning 0 allows normal human JS dialogs while reporting dialog state
        // to Go so agents see the active dialog and can dismiss it via CDP.
        char *origin = edzet_utf8_from_cef_str(origin_url);
        char *msg = edzet_utf8_from_cef_str(message_text);
        char *prompt = edzet_utf8_from_cef_str(default_prompt_text);
        edzetGoOnJSDialog(h->tab_id, origin, (int)dialog_type, msg, prompt);
        free(origin);
        free(msg);
        free(prompt);
    }

    edzet_release_cef_obj(callback);
    edzet_release_cef_obj(browser);
    return 0; // Use default dialog implementation so humans can interact naturally.
}

static int CEF_CALLBACK edzet_jsh_on_before_unload_dialog(
    struct _cef_jsdialog_handler_t *self,
    struct _cef_browser_t *browser,
    const cef_string_t *message_text,
    int is_reload,
    struct _cef_jsdialog_callback_t *callback) {
    (void)is_reload;
    edzet_jsdialog_handler_t *h = (edzet_jsdialog_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup) {
        char *msg = edzet_utf8_from_cef_str(message_text);
        edzetGoOnJSDialog(h->tab_id, "", 3 /* beforeunload */, msg, "");
        free(msg);
    }
    edzet_release_cef_obj(callback);
    edzet_release_cef_obj(browser);
    return 0;
}

static void CEF_CALLBACK edzet_jsh_on_reset_dialog_state(
    struct _cef_jsdialog_handler_t *self,
    struct _cef_browser_t *browser) {
    edzet_jsdialog_handler_t *h = (edzet_jsdialog_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup) {
        pthread_mutex_lock(&g_bridge_lock);
        edzet_tab_slot_t *slot = edzet_find_tab_locked(h->tab_id);
        if (slot != NULL && slot->js_callback != NULL) {
            edzet_release_cef_obj(slot->js_callback);
            slot->js_callback = NULL;
        }
        pthread_mutex_unlock(&g_bridge_lock);
        edzetGoOnDialogClosed(h->tab_id);
    }
    edzet_release_cef_obj(browser);
}

static void CEF_CALLBACK edzet_jsh_on_dialog_closed(
    struct _cef_jsdialog_handler_t *self,
    struct _cef_browser_t *browser) {
    edzet_jsdialog_handler_t *h = (edzet_jsdialog_handler_t *)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup) {
        pthread_mutex_lock(&g_bridge_lock);
        edzet_tab_slot_t *slot = edzet_find_tab_locked(h->tab_id);
        if (slot != NULL && slot->js_callback != NULL) {
            edzet_release_cef_obj(slot->js_callback);
            slot->js_callback = NULL;
        }
        pthread_mutex_unlock(&g_bridge_lock);
        edzetGoOnDialogClosed(h->tab_id);
    }
    edzet_release_cef_obj(browser);
}

// --- ContextMenuHandler ---
enum {
    EDZET_MENU_ID_ADD_NOTE = MENU_ID_USER_FIRST + 1,
};

typedef struct {
    cef_context_menu_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
} edzet_context_menu_handler_t;

EDZET_IMPL_REFCOUNT(edzet_context_menu_handler_t, handler)

static void CEF_CALLBACK edzet_cmh_on_before_context_menu(
    struct _cef_context_menu_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_frame_t *frame,
    struct _cef_context_menu_params_t *params,
    struct _cef_menu_model_t *model) {
    (void)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup && model != NULL && model->add_item != NULL) {
        if (model->get_count != NULL && model->get_count(model) > 0 && model->add_separator != NULL) {
            model->add_separator(model);
        }
        cef_string_t label;
        edzet_cef_str_from_utf8("Add note here", &label);
        model->add_item(model, EDZET_MENU_ID_ADD_NOTE, &label);
        edzet_cef_str_clear(&label);
    }
    edzet_release_cef_obj(model);
    edzet_release_cef_obj(params);
    edzet_release_cef_obj(frame);
    edzet_release_cef_obj(browser);
}

static int CEF_CALLBACK edzet_cmh_on_context_menu_command(
    struct _cef_context_menu_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_frame_t *frame,
    struct _cef_context_menu_params_t *params,
    int command_id,
    cef_event_flags_t event_flags) {
    (void)event_flags;
    edzet_context_menu_handler_t *h = (edzet_context_menu_handler_t *)self;
    int handled = 0;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup && command_id == EDZET_MENU_ID_ADD_NOTE) {
        int x = 0;
        int y = 0;
        if (params != NULL) {
            if (params->get_xcoord != NULL) {
                x = params->get_xcoord(params);
            }
            if (params->get_ycoord != NULL) {
                y = params->get_ycoord(params);
            }
        }
        edzetGoOnContextMenuAddNote(h->tab_id, x, y);
        handled = 1;
    }
    edzet_release_cef_obj(params);
    edzet_release_cef_obj(frame);
    edzet_release_cef_obj(browser);
    return handled;
}

// --- DownloadHandler ---
typedef struct {
    cef_download_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
} edzet_download_handler_t;

EDZET_IMPL_REFCOUNT(edzet_download_handler_t, handler)

static int CEF_CALLBACK edzet_dlh_on_before_download(
    struct _cef_download_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_download_item_t *download_item,
    const cef_string_t *suggested_name,
    struct _cef_before_download_callback_t *callback) {
    edzet_download_handler_t *h = (edzet_download_handler_t *)self;
    int valid = (download_item != NULL &&
                 (download_item->is_valid == NULL || download_item->is_valid(download_item)));
    if (valid && callback != NULL && callback->cont != NULL) {
        cef_string_userfree_t url16 =
            download_item->get_url != NULL ? download_item->get_url(download_item) : NULL;
        cef_string_userfree_t orig16 =
            download_item->get_original_url != NULL ? download_item->get_original_url(download_item) : NULL;
        cef_string_userfree_t mime16 =
            download_item->get_mime_type != NULL ? download_item->get_mime_type(download_item) : NULL;
        cef_string_userfree_t itemSuggested16 = NULL;
        if ((suggested_name == NULL || suggested_name->length == 0) &&
            download_item->get_suggested_file_name != NULL) {
            itemSuggested16 = download_item->get_suggested_file_name(download_item);
        }

        char *url_u8 = edzet_utf8_from_cef_str(url16);
        char *orig_u8 = edzet_utf8_from_cef_str(orig16);
        char *mime_u8 = edzet_utf8_from_cef_str(mime16);
        char *suggested_u8 = edzet_utf8_from_cef_str(
            (suggested_name != NULL && suggested_name->length > 0) ? suggested_name : itemSuggested16);

        char dest_path[4096];
        dest_path[0] = '\0';
        int allow = edzetGoOnBeforeDownload(
            h->tab_id, url_u8, orig_u8, suggested_u8, mime_u8, dest_path, sizeof(dest_path));
        if (allow != 0 && dest_path[0] != '\0') {
            cef_string_t cef_path;
            edzet_cef_str_from_utf8(dest_path, &cef_path);
            // show_dialog = 0 saves straight into the open vault's assets/ folder.
            callback->cont(callback, &cef_path, 0);
            edzet_cef_str_clear(&cef_path);
        }

        free(url_u8);
        free(orig_u8);
        free(mime_u8);
        free(suggested_u8);
        if (url16 != NULL && g_api.userfree_utf16_free != NULL) {
            g_api.userfree_utf16_free(url16);
        }
        if (orig16 != NULL && g_api.userfree_utf16_free != NULL) {
            g_api.userfree_utf16_free(orig16);
        }
        if (mime16 != NULL && g_api.userfree_utf16_free != NULL) {
            g_api.userfree_utf16_free(mime16);
        }
        if (itemSuggested16 != NULL && g_api.userfree_utf16_free != NULL) {
            g_api.userfree_utf16_free(itemSuggested16);
        }
    }

    edzet_release_cef_obj(callback);
    edzet_release_cef_obj(download_item);
    edzet_release_cef_obj(browser);
    // Always return 1 so disallowed downloads cancel cleanly when callback is
    // released unexecuted instead of falling back to a default OS Save dialog.
    return 1;
}

static void CEF_CALLBACK edzet_dlh_on_download_updated(
    struct _cef_download_handler_t *self,
    struct _cef_browser_t *browser,
    struct _cef_download_item_t *download_item,
    struct _cef_download_item_callback_t *callback) {
    edzet_download_handler_t *h = (edzet_download_handler_t *)self;
    int valid = (download_item != NULL &&
                 (download_item->is_valid == NULL || download_item->is_valid(download_item)));
    if (valid) {
        const char *state = NULL;
        if (download_item->is_complete != NULL && download_item->is_complete(download_item)) {
            state = "complete";
        } else if (download_item->is_canceled != NULL && download_item->is_canceled(download_item)) {
            state = "canceled";
        } else if (download_item->is_interrupted != NULL && download_item->is_interrupted(download_item)) {
            state = "interrupted";
        }
        if (state != NULL) {
            cef_string_userfree_t path16 =
                download_item->get_full_path != NULL ? download_item->get_full_path(download_item) : NULL;
            char *path_u8 = edzet_utf8_from_cef_str(path16);
            int64_t received =
                download_item->get_received_bytes != NULL ? download_item->get_received_bytes(download_item) : 0;
            edzetGoOnDownloadUpdated(h->tab_id, path_u8, (char *)state, received);
            free(path_u8);
            if (path16 != NULL && g_api.userfree_utf16_free != NULL) {
                g_api.userfree_utf16_free(path16);
            }
        }
    }
    edzet_release_cef_obj(callback);
    edzet_release_cef_obj(download_item);
    edzet_release_cef_obj(browser);
}

// --- FocusHandler ---
// Prevent CEF navigations, tab creations, page autofocus, and CDP actions from
// stealing macOS NSWindow firstResponder away from Edzet's Wails UI (e.g. Chat).
typedef struct {
    cef_focus_handler_t handler;
    _Atomic int ref_count;
    char tab_id[96];
} edzet_focus_handler_t;

EDZET_IMPL_REFCOUNT(edzet_focus_handler_t, handler)

static EdzetPageHost *edzet_page_host_for_browser(struct _cef_browser_t *browser) {
    if (browser == NULL || browser->get_host == NULL) {
        return nil;
    }
    EdzetPageHost *pageHost = nil;
    cef_browser_host_t *host = browser->get_host(browser);
    if (host != NULL) {
        if (host->get_window_handle != NULL) {
            cef_window_handle_t vh = host->get_window_handle(host);
            if (vh != NULL) {
                NSView *view = (__bridge NSView *)vh;
                if ([view.superview isKindOfClass:[EdzetPageHost class]]) {
                    pageHost = (EdzetPageHost *)view.superview;
                }
            }
        }
        edzet_release_cef_obj(host);
    }
    return pageHost;
}

static int CEF_CALLBACK edzet_focus_on_set_focus(
    struct _cef_focus_handler_t *self,
    struct _cef_browser_t *browser,
    cef_focus_source_t source) {
    (void)self;
    int cancel = 0;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup && browser != NULL) {
        EdzetPageHost *pageHost = edzet_page_host_for_browser(browser);
        if (source == FOCUS_SOURCE_NAVIGATION) {
            // Allow navigation focus only when the user is already focused in this CEF host;
            // never steal focus from Chat or the editor on navigation/tab open.
            if (pageHost == nil || ![pageHost allowsNavigationFocus]) {
                cancel = 1;
            }
        } else if (pageHost == nil || ![pageHost allowsFocusTransfer]) {
            cancel = 1;
        }
    }
    edzet_release_cef_obj(browser);
    return cancel;
}

static void CEF_CALLBACK edzet_focus_on_got_focus(
    struct _cef_focus_handler_t *self,
    struct _cef_browser_t *browser) {
    (void)self;
    int is_popup = (browser != NULL && browser->is_popup != NULL && browser->is_popup(browser));
    if (!is_popup && browser != NULL) {
        EdzetPageHost *pageHost = edzet_page_host_for_browser(browser);
        if (pageHost != nil && [pageHost shouldRejectGotFocus]) {
            cef_browser_host_t *host = browser->get_host != NULL ? browser->get_host(browser) : NULL;
            if (host != NULL) {
                if (host->set_focus != NULL) {
                    host->set_focus(host, 0);
                }
                edzet_release_cef_obj(host);
            }
            [pageHost restoreSiblingWebViewFocus];
        }
    }
    edzet_release_cef_obj(browser);
}

// --- Client ---
typedef struct {
    cef_client_t client;
    _Atomic int ref_count;
    edzet_life_span_handler_t *lsh;
    edzet_display_handler_t *dh;
    edzet_load_handler_t *lh;
    edzet_request_handler_t *rh;
    edzet_find_handler_t *fh;
    edzet_focus_handler_t *focus_h;
    edzet_jsdialog_handler_t *jsh;
    edzet_context_menu_handler_t *cmh;
    edzet_download_handler_t *dlh;
} edzet_client_t;

static void CEF_CALLBACK edzet_client_add_ref(cef_base_ref_counted_t *self) {
    edzet_client_t *obj = (edzet_client_t *)self;
    atomic_fetch_add_explicit(&obj->ref_count, 1, memory_order_relaxed);
}

static int CEF_CALLBACK edzet_client_release(cef_base_ref_counted_t *self) {
    edzet_client_t *obj = (edzet_client_t *)self;
    int prev = atomic_fetch_sub_explicit(&obj->ref_count, 1, memory_order_acq_rel);
    if (prev == 1) {
        if (obj->lsh) edzet_release_cef_obj(&obj->lsh->handler);
        if (obj->dh) edzet_release_cef_obj(&obj->dh->handler);
        if (obj->lh) edzet_release_cef_obj(&obj->lh->handler);
        if (obj->rh) edzet_release_cef_obj(&obj->rh->handler);
        if (obj->fh) edzet_release_cef_obj(&obj->fh->handler);
        if (obj->focus_h) edzet_release_cef_obj(&obj->focus_h->handler);
        if (obj->jsh) edzet_release_cef_obj(&obj->jsh->handler);
        if (obj->cmh) edzet_release_cef_obj(&obj->cmh->handler);
        if (obj->dlh) edzet_release_cef_obj(&obj->dlh->handler);
        free(obj);
        return 1;
    }
    return 0;
}

static int CEF_CALLBACK edzet_client_has_one_ref(cef_base_ref_counted_t *self) {
    edzet_client_t *obj = (edzet_client_t *)self;
    return atomic_load_explicit(&obj->ref_count, memory_order_acquire) == 1 ? 1 : 0;
}

static int CEF_CALLBACK edzet_client_has_at_least_one_ref(cef_base_ref_counted_t *self) {
    edzet_client_t *obj = (edzet_client_t *)self;
    return atomic_load_explicit(&obj->ref_count, memory_order_acquire) >= 1 ? 1 : 0;
}

static struct _cef_life_span_handler_t *CEF_CALLBACK edzet_client_get_lsh(struct _cef_client_t *self) {
    edzet_client_t *c = (edzet_client_t *)self;
    c->lsh->handler.base.add_ref(&c->lsh->handler.base);
    return &c->lsh->handler;
}

static struct _cef_display_handler_t *CEF_CALLBACK edzet_client_get_dh(struct _cef_client_t *self) {
    edzet_client_t *c = (edzet_client_t *)self;
    c->dh->handler.base.add_ref(&c->dh->handler.base);
    return &c->dh->handler;
}

static struct _cef_load_handler_t *CEF_CALLBACK edzet_client_get_lh(struct _cef_client_t *self) {
    edzet_client_t *c = (edzet_client_t *)self;
    c->lh->handler.base.add_ref(&c->lh->handler.base);
    return &c->lh->handler;
}

static struct _cef_request_handler_t *CEF_CALLBACK edzet_client_get_rh(struct _cef_client_t *self) {
    edzet_client_t *c = (edzet_client_t *)self;
    c->rh->handler.base.add_ref(&c->rh->handler.base);
    return &c->rh->handler;
}

static struct _cef_find_handler_t *CEF_CALLBACK edzet_client_get_fh(struct _cef_client_t *self) {
    edzet_client_t *c = (edzet_client_t *)self;
    c->fh->handler.base.add_ref(&c->fh->handler.base);
    return &c->fh->handler;
}

static struct _cef_focus_handler_t *CEF_CALLBACK edzet_client_get_focus_h(struct _cef_client_t *self) {
    edzet_client_t *c = (edzet_client_t *)self;
    c->focus_h->handler.base.add_ref(&c->focus_h->handler.base);
    return &c->focus_h->handler;
}

static struct _cef_jsdialog_handler_t *CEF_CALLBACK edzet_client_get_jsh(struct _cef_client_t *self) {
    edzet_client_t *c = (edzet_client_t *)self;
    c->jsh->handler.base.add_ref(&c->jsh->handler.base);
    return &c->jsh->handler;
}

static struct _cef_context_menu_handler_t *CEF_CALLBACK edzet_client_get_cmh(struct _cef_client_t *self) {
    edzet_client_t *c = (edzet_client_t *)self;
    c->cmh->handler.base.add_ref(&c->cmh->handler.base);
    return &c->cmh->handler;
}

static struct _cef_download_handler_t *CEF_CALLBACK edzet_client_get_dlh(struct _cef_client_t *self) {
    edzet_client_t *c = (edzet_client_t *)self;
    c->dlh->handler.base.add_ref(&c->dlh->handler.base);
    return &c->dlh->handler;
}

static edzet_client_t *edzet_client_create(const char *tab_id) {
    edzet_client_t *c = (edzet_client_t *)calloc(1, sizeof(edzet_client_t));
    if (c == NULL) {
        return NULL;
    }
    c->client.base.size = sizeof(cef_client_t);
    c->client.base.add_ref = edzet_client_add_ref;
    c->client.base.release = edzet_client_release;
    c->client.base.has_one_ref = edzet_client_has_one_ref;
    c->client.base.has_at_least_one_ref = edzet_client_has_at_least_one_ref;
    atomic_init(&c->ref_count, 1);

    c->lsh = (edzet_life_span_handler_t *)calloc(1, sizeof(edzet_life_span_handler_t));
    edzet_life_span_handler_t_init_base(c->lsh);
    edzet_copy_str(c->lsh->tab_id, sizeof(c->lsh->tab_id), tab_id);
    c->lsh->handler.on_before_popup = edzet_lsh_on_before_popup;
    c->lsh->handler.on_after_created = edzet_lsh_on_after_created;
    c->lsh->handler.do_close = edzet_lsh_do_close;
    c->lsh->handler.on_before_close = edzet_lsh_on_before_close;

    c->dh = (edzet_display_handler_t *)calloc(1, sizeof(edzet_display_handler_t));
    edzet_display_handler_t_init_base(c->dh);
    edzet_copy_str(c->dh->tab_id, sizeof(c->dh->tab_id), tab_id);
    c->dh->handler.on_address_change = edzet_dh_on_address_change;
    c->dh->handler.on_title_change = edzet_dh_on_title_change;
    c->dh->handler.on_favicon_urlchange = edzet_dh_on_favicon_urlchange;
    c->dh->handler.on_fullscreen_mode_change = edzet_dh_on_fullscreen_mode_change;

    c->lh = (edzet_load_handler_t *)calloc(1, sizeof(edzet_load_handler_t));
    edzet_load_handler_t_init_base(c->lh);
    edzet_copy_str(c->lh->tab_id, sizeof(c->lh->tab_id), tab_id);
    c->lh->handler.on_loading_state_change = edzet_lh_on_loading_state_change;
    c->lh->handler.on_load_error = edzet_lh_on_load_error;

    edzet_resource_request_handler_t *rrh =
        (edzet_resource_request_handler_t *)calloc(1, sizeof(edzet_resource_request_handler_t));
    edzet_resource_request_handler_t_init_base(rrh);
    edzet_copy_str(rrh->tab_id, sizeof(rrh->tab_id), tab_id);
    rrh->handler.on_before_resource_load = edzet_rrh_on_before_resource_load;

    c->rh = (edzet_request_handler_t *)calloc(1, sizeof(edzet_request_handler_t));
    c->rh->handler.base.size = sizeof(cef_request_handler_t);
    c->rh->handler.base.add_ref = edzet_rh_add_ref;
    c->rh->handler.base.release = edzet_rh_release;
    c->rh->handler.base.has_one_ref = edzet_rh_has_one_ref;
    c->rh->handler.base.has_at_least_one_ref = edzet_rh_has_at_least_one_ref;
    atomic_init(&c->rh->ref_count, 1);
    edzet_copy_str(c->rh->tab_id, sizeof(c->rh->tab_id), tab_id);
    c->rh->rrh = rrh;
    c->rh->handler.on_before_browse = edzet_rh_on_before_browse;
    c->rh->handler.get_resource_request_handler = edzet_rh_get_rrh;
    c->rh->handler.on_render_process_terminated = edzet_rh_on_render_process_terminated;

    c->fh = (edzet_find_handler_t *)calloc(1, sizeof(edzet_find_handler_t));
    edzet_find_handler_t_init_base(c->fh);
    edzet_copy_str(c->fh->tab_id, sizeof(c->fh->tab_id), tab_id);
    c->fh->handler.on_find_result = edzet_fh_on_find_result;

    c->focus_h = (edzet_focus_handler_t *)calloc(1, sizeof(edzet_focus_handler_t));
    edzet_focus_handler_t_init_base(c->focus_h);
    edzet_copy_str(c->focus_h->tab_id, sizeof(c->focus_h->tab_id), tab_id);
    c->focus_h->handler.on_set_focus = edzet_focus_on_set_focus;
    c->focus_h->handler.on_got_focus = edzet_focus_on_got_focus;

    c->jsh = (edzet_jsdialog_handler_t *)calloc(1, sizeof(edzet_jsdialog_handler_t));
    edzet_jsdialog_handler_t_init_base(c->jsh);
    edzet_copy_str(c->jsh->tab_id, sizeof(c->jsh->tab_id), tab_id);
    c->jsh->handler.on_jsdialog = edzet_jsh_on_jsdialog;
    c->jsh->handler.on_before_unload_dialog = edzet_jsh_on_before_unload_dialog;
    c->jsh->handler.on_reset_dialog_state = edzet_jsh_on_reset_dialog_state;
    c->jsh->handler.on_dialog_closed = edzet_jsh_on_dialog_closed;

    c->cmh = (edzet_context_menu_handler_t *)calloc(1, sizeof(edzet_context_menu_handler_t));
    edzet_context_menu_handler_t_init_base(c->cmh);
    edzet_copy_str(c->cmh->tab_id, sizeof(c->cmh->tab_id), tab_id);
    c->cmh->handler.on_before_context_menu = edzet_cmh_on_before_context_menu;
    c->cmh->handler.on_context_menu_command = edzet_cmh_on_context_menu_command;

    c->dlh = (edzet_download_handler_t *)calloc(1, sizeof(edzet_download_handler_t));
    edzet_download_handler_t_init_base(c->dlh);
    edzet_copy_str(c->dlh->tab_id, sizeof(c->dlh->tab_id), tab_id);
    c->dlh->handler.on_before_download = edzet_dlh_on_before_download;
    c->dlh->handler.on_download_updated = edzet_dlh_on_download_updated;

    c->client.get_life_span_handler = edzet_client_get_lsh;
    c->client.get_display_handler = edzet_client_get_dh;
    c->client.get_load_handler = edzet_client_get_lh;
    c->client.get_request_handler = edzet_client_get_rh;
    c->client.get_find_handler = edzet_client_get_fh;
    c->client.get_focus_handler = edzet_client_get_focus_h;
    c->client.get_jsdialog_handler = edzet_client_get_jsh;
    c->client.get_context_menu_handler = edzet_client_get_cmh;
    c->client.get_download_handler = edzet_client_get_dlh;
    return c;
}

// ---------------------------------------------------------------------------
// Fallback periodic 16ms pump timer (active only when >= 1 live tab is open)
// ---------------------------------------------------------------------------

static void edzet_start_fallback_pump_timer(void) {
    if (g_fallback_pump_timer != nil) {
        return;
    }
    dispatch_source_t timer = dispatch_source_create(
        DISPATCH_SOURCE_TYPE_TIMER, 0, 0, dispatch_get_main_queue());
    if (timer == nil) {
        return;
    }
    dispatch_source_set_timer(timer,
                              dispatch_time(DISPATCH_TIME_NOW, 16 * NSEC_PER_MSEC),
                              16 * NSEC_PER_MSEC,
                              4 * NSEC_PER_MSEC);
    dispatch_source_set_event_handler(timer, ^{
        if (edzet_cef_is_initialized() != 0 &&
            edzet_cef_modal_loop_depth() == 0 &&
            atomic_load(&g_live_tab_count) > 0) {
            edzet_cef_schedule_message_pump_work(0);
        }
    });
    dispatch_resume(timer);
    g_fallback_pump_timer = timer;
}

static void edzet_stop_fallback_pump_timer(void) {
    if (g_fallback_pump_timer != nil) {
        dispatch_source_cancel(g_fallback_pump_timer);
        g_fallback_pump_timer = nil;
    }
}

// ---------------------------------------------------------------------------
// Public C bridge entry points
// ---------------------------------------------------------------------------

static int edzet_resolve_cef_api(void *dl, char *err_buf, size_t err_buf_len) {
    memset(&g_api, 0, sizeof(g_api));
    if (dl == NULL) {
        if (err_buf && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "CEF runtime dl handle is null");
        }
        return -1;
    }

#define RESOLVE_SYM(FIELD, NAME)                                                \
    do {                                                                        \
        g_api.FIELD = (typeof(g_api.FIELD))dlsym(dl, NAME);                     \
        if (g_api.FIELD == NULL) {                                              \
            if (err_buf && err_buf_len > 0) {                                   \
                snprintf(err_buf, err_buf_len, "missing CEF symbol: %s", NAME); \
            }                                                                   \
            return -1;                                                          \
        }                                                                       \
    } while (0)

    RESOLVE_SYM(api_hash, "cef_api_hash");
    RESOLVE_SYM(initialize, "cef_initialize");
    RESOLVE_SYM(shutdown, "cef_shutdown");
    RESOLVE_SYM(do_message_loop_work, "cef_do_message_loop_work");
    RESOLVE_SYM(create_browser, "cef_browser_host_create_browser");
    RESOLVE_SYM(get_global_request_context, "cef_request_context_get_global_context");
    RESOLVE_SYM(create_request_context, "cef_request_context_create_context");
    RESOLVE_SYM(utf8_to_utf16, "cef_string_utf8_to_utf16");
    RESOLVE_SYM(utf16_to_utf8, "cef_string_utf16_to_utf8");
    RESOLVE_SYM(utf16_clear, "cef_string_utf16_clear");
    RESOLVE_SYM(utf8_clear, "cef_string_utf8_clear");
    RESOLVE_SYM(userfree_utf16_free, "cef_string_userfree_utf16_free");
    RESOLVE_SYM(string_list_size, "cef_string_list_size");
    RESOLVE_SYM(string_list_value, "cef_string_list_value");

#undef RESOLVE_SYM
    return 0;
}

static BOOL edzet_cef_nswindow_makeFirstResponder(id self, SEL _cmd, NSResponder *aResponder) {
    (void)_cmd;
    EdzetPageHost *targetHost = nil;
    if ([aResponder isKindOfClass:[NSView class]]) {
        NSView *v = (NSView *)aResponder;
        while (v != nil) {
            if ([v isKindOfClass:[EdzetPageHost class]]) {
                targetHost = (EdzetPageHost *)v;
                if (![targetHost allowsFocusTransfer]) {
                    return NO;
                }
                break;
            }
            v = v.superview;
        }
    }
    SEL origSel = @selector(edzet_cef_swizzled_makeFirstResponder:);
    IMP imp = [self methodForSelector:origSel];
    if (imp != NULL) {
        BOOL (*orig)(id, SEL, NSResponder *) = (BOOL (*)(id, SEL, NSResponder *))imp;
        BOOL ok = orig(self, origSel, aResponder);
        if (ok && [self isKindOfClass:[NSWindow class]]) {
            [EdzetPageHost clearAuthorizedFocusInViewTree:((NSWindow *)self).contentView except:targetHost];
        }
        return ok;
    }
    return NO;
}

static void edzet_cef_install_focus_guard(void) {
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        Class winClass = [NSWindow class];
        if (winClass == Nil) return;
        SEL origSel = @selector(makeFirstResponder:);
        SEL swizzledSel = @selector(edzet_cef_swizzled_makeFirstResponder:);
        Method origMethod = class_getInstanceMethod(winClass, origSel);
        if (origMethod != NULL) {
            if (class_addMethod(winClass, swizzledSel, (IMP)edzet_cef_nswindow_makeFirstResponder, method_getTypeEncoding(origMethod))) {
                Method swizzledMethod = class_getInstanceMethod(winClass, swizzledSel);
                if (swizzledMethod != NULL) {
                    method_exchangeImplementations(origMethod, swizzledMethod);
                }
            }
        }
    });
}

int edzet_cef_bridge_init(uintptr_t runtime_handle,
                          const edzet_cef_bridge_init_params_t *params,
                          char *err_buf,
                          size_t err_buf_len) {
    if (err_buf != NULL && err_buf_len > 0) {
        err_buf[0] = '\0';
    }
    if (runtime_handle == 0 || params == NULL) {
        if (err_buf && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "invalid CEF bridge init parameters");
        }
        return -1;
    }

    pthread_mutex_lock(&g_bridge_lock);
    if (g_bridge_ready) {
        pthread_mutex_unlock(&g_bridge_lock);
        return 0;
    }
    pthread_mutex_unlock(&g_bridge_lock);

    void *dl = edzet_cef_runtime_dl_handle(runtime_handle);
    if (edzet_resolve_cef_api(dl, err_buf, err_buf_len) != 0) {
        return -1;
    }

    // Copy strings before hopping onto the main thread.
    NSString *frameworkDir = params->framework_dir ? [NSString stringWithUTF8String:params->framework_dir] : @"";
    NSString *helperPath = params->helper_path ? [NSString stringWithUTF8String:params->helper_path] : @"";
    NSString *rootCache = params->root_cache_path ? [NSString stringWithUTF8String:params->root_cache_path] : @"";
    NSString *userAgent = params->user_agent ? [NSString stringWithUTF8String:params->user_agent] : @"";
    int debugPort = params->remote_debugging_port;

    __block int init_ok = 0;
    __block NSString *init_err = nil;

    edzet_bridge_main_sync(^{
        edzet_cef_install_focus_guard();
        // Configure CEF API version before any other CEF call.
        const char *hash = g_api.api_hash(CEF_API_VERSION_LAST, 0);
        if (hash == NULL || hash[0] == '\0') {
            init_err = [NSString stringWithFormat:@"cef_api_hash(%d) returned empty hash", CEF_API_VERSION_LAST];
            return;
        }
        if (strcmp(hash, CEF_API_HASH_PLATFORM) != 0) {
            init_err = [NSString stringWithFormat:@"CEF API hash mismatch: runtime=%s expected=%s",
                                                  hash, CEF_API_HASH_PLATFORM];
            return;
        }

        cef_settings_t settings;
        memset(&settings, 0, sizeof(settings));
        settings.size = sizeof(cef_settings_t);
        settings.no_sandbox = 1;
        settings.external_message_pump = 1;
        settings.multi_threaded_message_loop = 0;
        settings.remote_debugging_port = debugPort;
        settings.log_severity = LOGSEVERITY_WARNING;
        settings.disable_signal_handlers = 1;

        edzet_cef_str_from_utf8([frameworkDir UTF8String], &settings.framework_dir_path);
        edzet_cef_str_from_utf8([helperPath UTF8String], &settings.browser_subprocess_path);
        edzet_cef_str_from_utf8([rootCache UTF8String], &settings.root_cache_path);
        if ([rootCache length] > 0) {
            // Setting cache_path == root_cache_path persists the global default profile
            // once under <rootCache>/Default (never double-opening Default via a second
            // RequestContext and never falling back to incognito mode).
            edzet_cef_str_from_utf8([rootCache UTF8String], &settings.cache_path);
            settings.persist_session_cookies = 1;
        }
        edzet_cef_str_from_utf8([userAgent UTF8String], &settings.user_agent);
        edzet_cef_str_from_utf8("Edzet Browser", &settings.keychain_service_name);
        edzet_cef_str_from_utf8("Edzet", &settings.keychain_account_name);

        if ([rootCache length] > 0) {
            NSString *logFile = [rootCache stringByAppendingPathComponent:@"cef_debug.log"];
            edzet_cef_str_from_utf8([logFile UTF8String], &settings.log_file);
        }

        char *argv_buf[2];
        const char *prog = [[[NSProcessInfo processInfo] processName] UTF8String];
        argv_buf[0] = (char *)(prog != NULL ? prog : "Edzet");
        argv_buf[1] = NULL;
        cef_main_args_t main_args;
        main_args.argc = 1;
        main_args.argv = argv_buf;

        edzet_app_t *app = edzet_app_create(debugPort);
        // cef_initialize consumes 1 reference to app.
        int ok = g_api.initialize(&main_args, &settings, &app->app, NULL);

        edzet_cef_str_clear(&settings.framework_dir_path);
        edzet_cef_str_clear(&settings.browser_subprocess_path);
        edzet_cef_str_clear(&settings.root_cache_path);
        edzet_cef_str_clear(&settings.cache_path);
        edzet_cef_str_clear(&settings.user_agent);
        edzet_cef_str_clear(&settings.keychain_service_name);
        edzet_cef_str_clear(&settings.keychain_account_name);
        edzet_cef_str_clear(&settings.log_file);

        if (ok != 1) {
            init_err = @"cef_initialize returned failure";
            return;
        }

        edzet_cef_set_initialized(1);
        edzet_start_fallback_pump_timer();
        init_ok = 1;
    });

    if (!init_ok) {
        if (err_buf && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "%s",
                     init_err != nil ? [init_err UTF8String] : "cef_initialize failed");
        }
        return -1;
    }

    pthread_mutex_lock(&g_bridge_lock);
    g_bridge_ready = 1;
    g_remote_debug_port = debugPort;
    pthread_mutex_unlock(&g_bridge_lock);
    return 0;
}

static int edzet_is_default_profile(const char *profile_id,
                                    const char *cache_path,
                                    int ephemeral) {
    if (ephemeral) {
        return 0;
    }
    if (profile_id == NULL || profile_id[0] == '\0' ||
        strcasecmp(profile_id, "default") == 0) {
        return 1;
    }
    if (cache_path != NULL && cache_path[0] != '\0') {
        size_t len = strlen(cache_path);
        while (len > 1 && cache_path[len - 1] == '/') {
            len--;
        }
        const char *base = cache_path;
        for (size_t i = len; i > 0; i--) {
            if (cache_path[i - 1] == '/') {
                base = cache_path + i;
                break;
            }
        }
        size_t base_len = (size_t)((cache_path + len) - base);
        if (base_len == 7 && strncasecmp(base, "default", 7) == 0) {
            return 1;
        }
    }
    return 0;
}

static cef_request_context_t *edzet_get_or_create_rc_on_main(const char *profile_id,
                                                             const char *cache_path,
                                                             int ephemeral) {
    // Use Chromium's global default RequestContext (NULL) for the built-in "default"
    // profile so we never double-open <rootCache>/Default on case-insensitive APFS.
    if (edzet_is_default_profile(profile_id, cache_path, ephemeral)) {
        return NULL;
    }

    if (!ephemeral && profile_id != NULL && profile_id[0] != '\0') {
        pthread_mutex_lock(&g_bridge_lock);
        for (edzet_rc_slot_t *cur = g_contexts; cur != NULL; cur = cur->next) {
            if (strcmp(cur->profile_id, profile_id) == 0 && cur->context != NULL) {
                cef_request_context_t *rc = cur->context;
                // Add ref for caller (cef_browser_host_create_browser consumes 1 ref).
                rc->base.base.add_ref(&rc->base.base);
                pthread_mutex_unlock(&g_bridge_lock);
                return rc;
            }
        }
        pthread_mutex_unlock(&g_bridge_lock);
    }

    cef_request_context_settings_t rc_settings;
    memset(&rc_settings, 0, sizeof(rc_settings));
    rc_settings.size = sizeof(cef_request_context_settings_t);
    if (!ephemeral && cache_path != NULL && cache_path[0] != '\0') {
        edzet_cef_str_from_utf8(cache_path, &rc_settings.cache_path);
        rc_settings.persist_session_cookies = 1;
    } else {
        rc_settings.persist_session_cookies = 0;
    }

    cef_request_context_t *rc = g_api.create_request_context(&rc_settings, NULL);
    edzet_cef_str_clear(&rc_settings.cache_path);
    if (rc == NULL) {
        return NULL;
    }

    if (!ephemeral && profile_id != NULL && profile_id[0] != '\0') {
        edzet_rc_slot_t *slot = (edzet_rc_slot_t *)calloc(1, sizeof(edzet_rc_slot_t));
        if (slot != NULL) {
            edzet_copy_str(slot->profile_id, sizeof(slot->profile_id), profile_id);
            // Retain one reference in g_contexts cache; caller receives the original ref.
            rc->base.base.add_ref(&rc->base.base);
            slot->context = rc;
            pthread_mutex_lock(&g_bridge_lock);
            slot->next = g_contexts;
            g_contexts = slot;
            pthread_mutex_unlock(&g_bridge_lock);
        }
    }
    return rc;
}

int edzet_cef_bridge_open_tab(const edzet_cef_bridge_tab_params_t *params,
                              char *err_buf,
                              size_t err_buf_len) {
    if (err_buf && err_buf_len > 0) {
        err_buf[0] = '\0';
    }
    if (params == NULL || params->tab_id == NULL || params->tab_id[0] == '\0') {
        if (err_buf && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "tab_id is empty");
        }
        return -1;
    }
    if (!g_bridge_ready || edzet_cef_is_initialized() == 0) {
        if (err_buf && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "CEF bridge is not initialized");
        }
        return -1;
    }

    // Register slot before calling cef_browser_host_create_browser so
    // on_after_created always finds it.
    edzet_tab_slot_t *slot = (edzet_tab_slot_t *)calloc(1, sizeof(edzet_tab_slot_t));
    if (slot == NULL) {
        if (err_buf && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "out of memory allocating tab slot");
        }
        return -1;
    }
    edzet_copy_str(slot->tab_id, sizeof(slot->tab_id), params->tab_id);
    edzet_copy_str(slot->profile_id, sizeof(slot->profile_id), params->profile_id);
    slot->x = params->x;
    slot->y = params->y;
    slot->width = params->width > 0 ? params->width : 800;
    slot->height = params->height > 0 ? params->height : 600;
    memcpy(slot->chrome, params->chrome, sizeof(slot->chrome));
    slot->visible = params->visible ? 1 : 0;

    pthread_mutex_lock(&g_bridge_lock);
    slot->next = g_tabs;
    g_tabs = slot;
    pthread_mutex_unlock(&g_bridge_lock);

    NSString *tabID = [NSString stringWithUTF8String:params->tab_id];
    NSString *profileID = params->profile_id ? [NSString stringWithUTF8String:params->profile_id] : @"default";
    NSString *cachePath = params->cache_path ? [NSString stringWithUTF8String:params->cache_path] : @"";
    NSString *urlStr = params->url ? [NSString stringWithUTF8String:params->url] : @"about:blank";
    int ephemeral = params->ephemeral ? 1 : 0;
    uintptr_t parentHandle = params->parent_window_handle;
    double x = slot->x;
    double y = slot->y;
    double w = slot->width;
    double h = slot->height;
    int visible = slot->visible;

    __block int ok = 0;
    __block NSString *open_err = nil;

    edzet_bridge_main_sync(^{
        NSView *parentView = nil;
        if (parentHandle != 0) {
            id obj = (__bridge id)(void *)parentHandle;
            if ([obj isKindOfClass:[NSWindow class]]) {
                parentView = [(NSWindow *)obj contentView];
            } else if ([obj isKindOfClass:[NSView class]]) {
                parentView = (NSView *)obj;
            }
        }
        if (parentView == nil) {
            open_err = @"parent NSWindow/NSView handle is not available";
            return;
        }

        NSRect frame = edzet_compute_view_frame(parentView, x, y, w, h);

        cef_window_info_t window_info;
        memset(&window_info, 0, sizeof(window_info));
        window_info.size = sizeof(cef_window_info_t);
        EdzetPageHost *container = [[EdzetPageHost alloc] initWithFrame:frame];
        container.wantsLayer = YES;
        // Keep the CSS top edge anchored between AppKit and WebKit resize ticks.
        container.autoresizingMask = parentView.isFlipped ? NSViewMaxYMargin : NSViewMinYMargin;
        container.hidden = YES;
        [parentView addSubview:container];
        window_info.parent_view = (__bridge void *)container;
        frame = container.bounds;
        window_info.bounds.x = (int)lround(frame.origin.x);
        window_info.bounds.y = (int)lround(frame.origin.y);
        window_info.bounds.width = (int)lround(frame.size.width);
        window_info.bounds.height = (int)lround(frame.size.height);
        window_info.hidden = visible ? 0 : 1;
        window_info.runtime_style = CEF_RUNTIME_STYLE_ALLOY;

        cef_browser_settings_t browser_settings;
        memset(&browser_settings, 0, sizeof(browser_settings));
        browser_settings.size = sizeof(cef_browser_settings_t);
        browser_settings.javascript = STATE_ENABLED;
        browser_settings.local_storage = STATE_ENABLED;
        browser_settings.webgl = STATE_ENABLED;
        browser_settings.background_color = 0xFFFFFFFF;

        cef_string_t cef_url;
        edzet_cef_str_from_utf8([urlStr UTF8String], &cef_url);

        cef_request_context_t *rc = edzet_get_or_create_rc_on_main(
            [profileID UTF8String], [cachePath UTF8String], ephemeral);
        edzet_client_t *client = edzet_client_create([tabID UTF8String]);

        // create_browser consumes 1 ref to client and 1 ref to rc.
        int created = g_api.create_browser(
            &window_info, &client->client, &cef_url, &browser_settings, NULL, rc);
        edzet_cef_str_clear(&cef_url);

        if (created != 1) {
            [container removeFromSuperview];
            open_err = @"cef_browser_host_create_browser returned false";
            return;
        }
        ok = 1;
    });

    if (!ok) {
        pthread_mutex_lock(&g_bridge_lock);
        edzet_remove_tab_locked(params->tab_id);
        pthread_mutex_unlock(&g_bridge_lock);
        if (err_buf && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "%s",
                     open_err != nil ? [open_err UTF8String] : "failed to create CEF browser");
        }
        return -1;
    }

    edzet_cef_schedule_message_pump_work(0);
    return 0;
}

int edzet_cef_bridge_close_tab(const char *tab_id) {
    if (tab_id == NULL || !g_bridge_ready) {
        return 0;
    }
    cef_browser_t *br = NULL;
    pthread_mutex_lock(&g_bridge_lock);
    edzet_tab_slot_t *slot = edzet_find_tab_locked(tab_id);
    if (slot != NULL) {
        slot->closing = 1;
        if (slot->browser != NULL) {
            br = slot->browser;
            br->base.add_ref(&br->base);
        } else {
            // Browser never finished creating; remove slot now.
            edzet_remove_tab_locked(tab_id);
        }
    }
    pthread_mutex_unlock(&g_bridge_lock);

    if (br != NULL) {
        edzet_bridge_main_async(^{
            cef_browser_host_t *host = br->get_host != NULL ? br->get_host(br) : NULL;
            if (host != NULL) {
                host->close_browser(host, 1);
                edzet_release_cef_obj(host);
            }
            edzet_release_cef_obj(br);
        });
        edzet_cef_schedule_message_pump_work(0);
    }
    return 0;
}

int edzet_cef_bridge_navigate(const char *tab_id, const char *url) {
    if (tab_id == NULL || url == NULL || !g_bridge_ready) {
        return -1;
    }
    cef_browser_t *br = edzet_retain_browser(tab_id);
    if (br == NULL) {
        return 0;
    }
    NSString *urlCopy = [NSString stringWithUTF8String:url];
    edzet_bridge_main_async(^{
        cef_frame_t *frame = br->get_main_frame != NULL ? br->get_main_frame(br) : NULL;
        if (frame != NULL) {
            cef_string_t cef_url;
            edzet_cef_str_from_utf8([urlCopy UTF8String], &cef_url);
            frame->load_url(frame, &cef_url);
            edzet_cef_str_clear(&cef_url);
            edzet_release_cef_obj(frame);
        }
        edzet_release_cef_obj(br);
    });
    edzet_cef_schedule_message_pump_work(0);
    return 0;
}

int edzet_cef_bridge_go_back(const char *tab_id) {
    cef_browser_t *br = edzet_retain_browser(tab_id);
    if (br == NULL) {
        return 0;
    }
    edzet_bridge_main_async(^{
        if (br->go_back != NULL) {
            br->go_back(br);
        }
        edzet_release_cef_obj(br);
    });
    edzet_cef_schedule_message_pump_work(0);
    return 0;
}

int edzet_cef_bridge_go_forward(const char *tab_id) {
    cef_browser_t *br = edzet_retain_browser(tab_id);
    if (br == NULL) {
        return 0;
    }
    edzet_bridge_main_async(^{
        if (br->go_forward != NULL) {
            br->go_forward(br);
        }
        edzet_release_cef_obj(br);
    });
    edzet_cef_schedule_message_pump_work(0);
    return 0;
}

int edzet_cef_bridge_reload(const char *tab_id, int ignore_cache) {
    cef_browser_t *br = edzet_retain_browser(tab_id);
    if (br == NULL) {
        return 0;
    }
    edzet_bridge_main_async(^{
        if (ignore_cache && br->reload_ignore_cache != NULL) {
            br->reload_ignore_cache(br);
        } else if (br->reload != NULL) {
            br->reload(br);
        }
        edzet_release_cef_obj(br);
    });
    edzet_cef_schedule_message_pump_work(0);
    return 0;
}

int edzet_cef_bridge_stop(const char *tab_id) {
    cef_browser_t *br = edzet_retain_browser(tab_id);
    if (br == NULL) {
        return 0;
    }
    edzet_bridge_main_async(^{
        if (br->stop_load != NULL) {
            br->stop_load(br);
        }
        edzet_release_cef_obj(br);
    });
    return 0;
}

int edzet_cef_bridge_set_zoom(const char *tab_id, double zoom_level) {
    cef_browser_t *br = edzet_retain_browser(tab_id);
    if (br == NULL) {
        return 0;
    }
    edzet_bridge_main_async(^{
        cef_browser_host_t *host = br->get_host != NULL ? br->get_host(br) : NULL;
        if (host != NULL) {
            if (host->set_zoom_level != NULL) {
                host->set_zoom_level(host, zoom_level);
            }
            edzet_release_cef_obj(host);
        }
        edzet_release_cef_obj(br);
    });
    return 0;
}

int edzet_cef_bridge_set_muted(const char *tab_id, int muted) {
    cef_browser_t *br = edzet_retain_browser(tab_id);
    if (br == NULL) {
        return 0;
    }
    edzet_bridge_main_async(^{
        cef_browser_host_t *host = br->get_host != NULL ? br->get_host(br) : NULL;
        if (host != NULL) {
            if (host->set_audio_muted != NULL) {
                host->set_audio_muted(host, muted ? 1 : 0);
            }
            edzet_release_cef_obj(host);
        }
        edzet_release_cef_obj(br);
    });
    return 0;
}

int edzet_cef_bridge_find(const char *tab_id,
                          const char *query,
                          int forward,
                          int match_case,
                          int find_next) {
    if (tab_id == NULL || query == NULL) {
        return 0;
    }
    cef_browser_t *br = edzet_retain_browser(tab_id);
    if (br == NULL) {
        return 0;
    }
    NSString *qCopy = [NSString stringWithUTF8String:query];
    edzet_bridge_main_async(^{
        cef_browser_host_t *host = br->get_host != NULL ? br->get_host(br) : NULL;
        if (host != NULL) {
            if (host->find != NULL) {
                cef_string_t q16;
                edzet_cef_str_from_utf8([qCopy UTF8String], &q16);
                host->find(host, &q16, forward ? 1 : 0, match_case ? 1 : 0, find_next ? 1 : 0);
                edzet_cef_str_clear(&q16);
            }
            edzet_release_cef_obj(host);
        }
        edzet_release_cef_obj(br);
    });
    edzet_cef_schedule_message_pump_work(0);
    return 0;
}

int edzet_cef_bridge_stop_find(const char *tab_id, int clear_selection) {
    cef_browser_t *br = edzet_retain_browser(tab_id);
    if (br == NULL) {
        return 0;
    }
    edzet_bridge_main_async(^{
        cef_browser_host_t *host = br->get_host != NULL ? br->get_host(br) : NULL;
        if (host != NULL) {
            if (host->stop_finding != NULL) {
                host->stop_finding(host, clear_selection ? 1 : 0);
            }
            edzet_release_cef_obj(host);
        }
        edzet_release_cef_obj(br);
    });
    return 0;
}

int edzet_cef_bridge_set_bounds(const char *tab_id,
                                double x,
                                double y,
                                double width,
                                double height, const double *chrome) {
    if (tab_id == NULL) {
        return 0;
    }
    if (width < 0) width = 0;
    if (height < 0) height = 0;

    int schedule = 0;
    pthread_mutex_lock(&g_bridge_lock);
    edzet_tab_slot_t *slot = edzet_find_tab_locked(tab_id);
    if (slot != NULL) {
        slot->x = x;
        slot->y = y;
        slot->width = width;
        slot->height = height;
        memcpy(slot->chrome, chrome, sizeof(slot->chrome));
        if (slot->visible && slot->view_handle && !slot->geometry_pending) {
            slot->geometry_pending = 1;
            schedule = 1;
        }
    }
    pthread_mutex_unlock(&g_bridge_lock);

    if (schedule) {
        NSString *tabCopy = [NSString stringWithUTF8String:tab_id];
        edzet_bridge_main_async(^{
            edzet_sync_tab_geometry_on_main(tabCopy);
        });
    }
    return 0;
}

int edzet_cef_bridge_set_visible(const char *tab_id, int visible) {
    if (tab_id == NULL) {
        return 0;
    }
    int schedule = 0;
    int vis = visible ? 1 : 0;
    pthread_mutex_lock(&g_bridge_lock);
    edzet_tab_slot_t *slot = edzet_find_tab_locked(tab_id);
    if (slot != NULL && slot->visible != vis) {
        slot->visible = vis;
        if (slot->view_handle && !slot->geometry_pending) {
            slot->geometry_pending = 1;
            schedule = 1;
        }
    }
    pthread_mutex_unlock(&g_bridge_lock);

    if (schedule) {
        NSString *tabCopy = [NSString stringWithUTF8String:tab_id];
        edzet_bridge_main_async(^{
            edzet_sync_tab_geometry_on_main(tabCopy);
        });
    }
    return 0;
}

int edzet_cef_bridge_resolve_jsdialog(const char *tab_id,
                                      int accept,
                                      const char *prompt_text) {
    if (tab_id == NULL) {
        return 0;
    }
    cef_jsdialog_callback_t *cb = NULL;
    pthread_mutex_lock(&g_bridge_lock);
    edzet_tab_slot_t *slot = edzet_find_tab_locked(tab_id);
    if (slot != NULL && slot->js_callback != NULL) {
        cb = slot->js_callback;
        slot->js_callback = NULL;
    }
    pthread_mutex_unlock(&g_bridge_lock);

    if (cb != NULL) {
        NSString *pCopy = prompt_text ? [NSString stringWithUTF8String:prompt_text] : @"";
        edzet_bridge_main_async(^{
            cef_string_t p16;
            edzet_cef_str_from_utf8([pCopy UTF8String], &p16);
            cb->cont(cb, accept ? 1 : 0, &p16);
            edzet_cef_str_clear(&p16);
            edzet_release_cef_obj(cb);
        });
    }
    return 0;
}

void edzet_cef_bridge_clear_profile(const char *profile_id) {
    if (profile_id == NULL || !g_bridge_ready) {
        return;
    }
    if (strcasecmp(profile_id, "default") == 0) {
        edzet_bridge_main_async(^{
            if (g_api.get_global_request_context != NULL) {
                cef_request_context_t *global_rc = g_api.get_global_request_context();
                if (global_rc != NULL) {
                    if (global_rc->clear_http_cache != NULL) {
                        global_rc->clear_http_cache(global_rc, NULL);
                    }
                    global_rc->base.base.release(&global_rc->base.base);
                }
            }
        });
        return;
    }
    cef_request_context_t *rc = NULL;
    pthread_mutex_lock(&g_bridge_lock);
    edzet_rc_slot_t **pp = &g_contexts;
    while (*pp != NULL) {
        if (strcmp((*pp)->profile_id, profile_id) == 0) {
            edzet_rc_slot_t *dead = *pp;
            *pp = dead->next;
            rc = dead->context;
            free(dead);
            break;
        }
        pp = &((*pp)->next);
    }
    pthread_mutex_unlock(&g_bridge_lock);

    if (rc != NULL) {
        edzet_bridge_main_async(^{
            if (rc->clear_http_cache != NULL) {
                rc->clear_http_cache(rc, NULL);
            }
            rc->base.base.release(&rc->base.base);
        });
    }
}

// The retained CEF browser is the authority for the target. Remote viewing
// never enumerates DevTools endpoints, other tabs or desktop windows.
extern void edzetPageReply(int id, void *bytes, size_t length);
extern int edzetPagePending(int id);
typedef struct {
    cef_dev_tools_message_observer_t observer;
    _Atomic int ref_count;
    int request_id;
} edzet_page_observer_t;
EDZET_IMPL_REFCOUNT(edzet_page_observer_t, observer)

static void CEF_CALLBACK edzet_page_result(cef_dev_tools_message_observer_t *self,
        cef_browser_t *browser, int request_id, int success, const void *result, size_t size) {
    if (((edzet_page_observer_t *)self)->request_id == request_id) {
        if (success && !size) {
            edzetPageReply(request_id, (void *)"{}", 2);
        } else {
            edzetPageReply(request_id, success ? (void *)result : NULL, size);
        }
    }
    edzet_release_cef_obj(browser);
}

// Registrations belong to the CEF UI thread, including on timeout or exit.
static NSMutableDictionary<NSNumber *, NSValue *> *edzet_page_registrations;

void edzet_page_finish(int request_id) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSValue *entry = edzet_page_registrations[@(request_id)];
        [edzet_page_registrations removeObjectForKey:@(request_id)];
        edzet_release_cef_obj(entry.pointerValue);
    });
}

void edzet_page_request(const char *tab, int request_id, const char *json) {
    NSString *target = [NSString stringWithUTF8String:tab];
    NSData *message = [NSData dataWithBytes:json length:strlen(json)];
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!edzetPagePending(request_id)) return;
        pthread_mutex_lock(&g_bridge_lock);
        edzet_tab_slot_t *slot = edzet_find_tab_locked(target.UTF8String);
        cef_browser_t *br = g_bridge_ready && slot && slot->visible && !slot->closing ?
            slot->browser : NULL;
        if (br) br->base.add_ref(&br->base);
        pthread_mutex_unlock(&g_bridge_lock);
        cef_browser_host_t *host = br ? br->get_host(br) : NULL;
        int sent = 0;
        if (host) {
            edzet_page_observer_t *observer = calloc(1, sizeof(*observer));
            if (observer) {
                edzet_page_observer_t_init_base(observer);
                observer->request_id = request_id;
                observer->observer.on_dev_tools_method_result = edzet_page_result;
                // CEF consumes the observer reference.
                void *registration = host->add_dev_tools_message_observer(host, &observer->observer);
                if (registration) {
                    if (!edzet_page_registrations) edzet_page_registrations = [NSMutableDictionary new];
                    edzet_page_registrations[@(request_id)] = [NSValue valueWithPointer:registration];
                    sent = host->send_dev_tools_message(host, message.bytes, message.length);
                }
            }
        }
        edzet_release_cef_obj(host);
        edzet_release_cef_obj(br);
        if (!sent) edzetPageReply(request_id, NULL, 0);
    });
}

void edzet_cef_bridge_shutdown(void) {
    pthread_mutex_lock(&g_bridge_lock);
    int was_ready = g_bridge_ready;
    g_bridge_ready = 0;
    g_remote_debug_port = 0;
    pthread_mutex_unlock(&g_bridge_lock);

    if (!was_ready) {
        return;
    }

    edzet_cef_set_shutting_down(1);

    dispatch_block_t shutdown_block = ^{
        for (NSNumber *key in edzet_page_registrations) {
            edzetPageReply(key.intValue, NULL, 0);
            edzet_release_cef_obj(edzet_page_registrations[key].pointerValue);
        }
        edzet_page_registrations = nil;
        edzet_stop_fallback_pump_timer();

        // Request force-close on every remaining live browser.
        pthread_mutex_lock(&g_bridge_lock);
        for (edzet_tab_slot_t *cur = g_tabs; cur != NULL; cur = cur->next) {
            if (cur->browser != NULL) {
                cef_browser_t *br = cur->browser;
                br->base.add_ref(&br->base);
                pthread_mutex_unlock(&g_bridge_lock);

                cef_browser_host_t *host = br->get_host != NULL ? br->get_host(br) : NULL;
                if (host != NULL) {
                    host->close_browser(host, 1);
                    edzet_release_cef_obj(host);
                }
                edzet_release_cef_obj(br);

                pthread_mutex_lock(&g_bridge_lock);
                break; // List may mutate during close; pump loop below drains remaining.
            }
        }
        pthread_mutex_unlock(&g_bridge_lock);

        // Drain CEF close callbacks briefly before calling cef_shutdown.
        if (g_api.do_message_loop_work != NULL) {
            for (int i = 0; i < 40; i++) {
                pthread_mutex_lock(&g_bridge_lock);
                int remaining = (g_tabs != NULL);
                pthread_mutex_unlock(&g_bridge_lock);
                if (!remaining) {
                    break;
                }
                g_api.do_message_loop_work();
                [[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode
                                         beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.01]];
            }
        }

        // Release any remaining tab slots and cached request contexts.
        pthread_mutex_lock(&g_bridge_lock);
        while (g_tabs != NULL) {
            edzet_tab_slot_t *dead = g_tabs;
            g_tabs = dead->next;
            if (dead->js_callback != NULL) {
                edzet_release_cef_obj(dead->js_callback);
            }
            if (dead->browser != NULL) {
                edzet_release_cef_obj(dead->browser);
            }
            free(dead);
        }
        while (g_contexts != NULL) {
            edzet_rc_slot_t *dead = g_contexts;
            g_contexts = dead->next;
            if (dead->context != NULL) {
                dead->context->base.base.release(&dead->context->base.base);
            }
            free(dead);
        }
        pthread_mutex_unlock(&g_bridge_lock);

        atomic_store(&g_live_tab_count, 0);
        edzet_cef_set_initialized(0);

        if (g_api.shutdown != NULL) {
            g_api.shutdown();
        }
        memset(&g_api, 0, sizeof(g_api));
    };

    if ([NSThread isMainThread]) {
        shutdown_block();
    } else {
        dispatch_sync(dispatch_get_main_queue(), shutdown_block);
    }
    edzet_cef_set_shutting_down(0);
}
