#ifndef EDZET_CEF_LOADER_DARWIN_H
#define EDZET_CEF_LOADER_DARWIN_H

#include <stddef.h>
#include <stdint.h>

// Installs the lightweight CefAppProtocol swizzle on NSApplication without
// linking against CEF or creating a GUI application window.
int edzet_cef_install_app_protocol_hook(void);
int edzet_cef_app_protocol_hook_installed(void);
int edzet_cef_is_handling_send_event(void);
void edzet_cef_set_handling_send_event(int handling);

// Dynamically loads the CEF framework library via dlopen and resolves
// cef_load_library / cef_do_message_loop_work symbols.
uintptr_t edzet_cef_load_runtime(const char *framework_path,
                                 int *has_load_symbol,
                                 int *has_pump_symbol,
                                 char *err_buf,
                                 size_t err_buf_len);
void edzet_cef_unload_runtime(uintptr_t handle);
void *edzet_cef_runtime_dl_handle(uintptr_t handle);
int edzet_cef_probe_core_symbols(uintptr_t handle, char *missing_buf, size_t missing_buf_len);
void edzet_cef_set_initialized(int initialized);
int edzet_cef_is_initialized(void);
void edzet_cef_set_shutting_down(int shutting_down);
int edzet_cef_is_shutting_down(void);

// External message pump GCD main-queue bridge and modal-loop nesting guard.
void edzet_cef_schedule_message_pump_work(int64_t delay_ms);
void edzet_cef_enter_modal_loop(void);
void edzet_cef_leave_modal_loop(void);
int edzet_cef_modal_loop_depth(void);

// Native NSView child-view helpers for SetAsChild embedding.
double edzet_cef_flip_y(double parent_height, int parent_is_flipped, double y, double height);
uintptr_t edzet_cef_create_child_view(uintptr_t parent_nsview,
                                      double x, double y,
                                      double width, double height);
void edzet_cef_set_child_view_bounds(uintptr_t child_nsview,
                                     double x, double y,
                                     double width, double height);
void edzet_cef_set_child_view_visible(uintptr_t child_nsview, int visible);
void edzet_cef_destroy_child_view(uintptr_t child_nsview);

#endif // EDZET_CEF_LOADER_DARWIN_H
