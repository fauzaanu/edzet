#ifndef EDZET_BLOOD_MAC_BRIDGE_H
#define EDZET_BLOOD_MAC_BRIDGE_H

#include <stddef.h>
#include <stdint.h>

// Writes the canonical UTF-8 path of the current executable into `out_buf`
// (not NUL-terminated beyond capacity) and returns the byte length written,
// or -1 on error.
int32_t blood_shell_exe_path(uint8_t *out_buf, size_t out_len);

// Strictly headless smoke check (zero GUI windows, pure Foundation NSURLSession):
// 1. Verifies GET `url` returns HTTP 200 OK with HTML content.
// 2. Verifies authenticated WebSocket connection to `shell_ws` using
//    `X-Edzet-Shell-Token: <shell_token>` opens and responds to a ping.
// Returns 0 on success, non-zero on failure.
int32_t blood_shell_headless_smoke(
    const char *url,
    const char *shell_ws,
    const char *shell_token
);

// Runs the native macOS Cocoa NSApplication + WKWebView + ShellBridge event loop.
// Terminates `core_pid` cleanly on exit or signal.
// Returns 0 on clean exit, non-zero on error.
int32_t blood_shell_run(
    const char *url,
    const char *shell_ws,
    const char *shell_token,
    int32_t core_pid
);

#endif
