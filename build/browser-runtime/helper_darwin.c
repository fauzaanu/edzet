// Edzet Browser CEF subprocess helper for macOS arm64.
// Dynamically loads Chromium Embedded Framework.framework at runtime with zero
// link-time CEF dependency and runs cef_execute_process().

#define CEF_API_VERSION 15600

#include <dlfcn.h>
#include <libgen.h>
#include <limits.h>
#include <mach-o/dyld.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "include/capi/cef_app_capi.h"
#include "include/cef_api_hash.h"

_Static_assert(CEF_API_VERSION == CEF_API_VERSION_LAST,
               "helper_darwin.c CEF_API_VERSION must match CEF_API_VERSION_LAST");

typedef const char* (*cef_api_hash_fn)(int version, int entry);
typedef int (*cef_execute_process_fn)(const cef_main_args_t* args,
                                      cef_app_t* application,
                                      void* windows_sandbox_info);

static const char kFrameworkBinaryRel[] =
    "Chromium Embedded Framework.framework/Chromium Embedded Framework";
static const char kFrameworkDirFlag[] = "--framework-dir-path=";

static int resolve_framework_path(int argc, char* argv[], char* out, size_t out_len) {
    // 1. Honor explicit --framework-dir-path=<dir> passed by the browser process.
    const size_t flag_len = strlen(kFrameworkDirFlag);
    for (int i = 1; i < argc; i++) {
        if (argv[i] != NULL && strncmp(argv[i], kFrameworkDirFlag, flag_len) == 0) {
            const char* dir = argv[i] + flag_len;
            if (dir[0] != '\0') {
                int n = snprintf(out, out_len, "%s/Chromium Embedded Framework", dir);
                if (n > 0 && (size_t)n < out_len && access(out, R_OK) == 0) {
                    return 1;
                }
            }
        }
    }

    // 2. Resolve relative to this helper bundle:
    //    <runtimeDir>/Edzet Helper*.app/Contents/MacOS/Edzet Helper*
    //    -> ../../../Chromium Embedded Framework.framework/Chromium Embedded Framework
    uint32_t exec_size = 0;
    _NSGetExecutablePath(NULL, &exec_size);
    if (exec_size == 0) {
        return 0;
    }

    char* exec_buf = (char*)malloc(exec_size + 1);
    if (exec_buf == NULL) {
        return 0;
    }
    if (_NSGetExecutablePath(exec_buf, &exec_size) != 0) {
        free(exec_buf);
        return 0;
    }
    exec_buf[exec_size] = '\0';

    char resolved_exec[PATH_MAX];
    const char* target_exec = realpath(exec_buf, resolved_exec) != NULL ? resolved_exec : exec_buf;

    char exec_copy[PATH_MAX];
    int copy_n = snprintf(exec_copy, sizeof(exec_copy), "%s", target_exec);
    free(exec_buf);
    if (copy_n <= 0 || (size_t)copy_n >= sizeof(exec_copy)) {
        return 0;
    }

    char* exec_dir = dirname(exec_copy);
    if (exec_dir == NULL) {
        return 0;
    }

    char candidate[PATH_MAX];
    int n = snprintf(candidate, sizeof(candidate), "%s/../../../%s", exec_dir, kFrameworkBinaryRel);
    if (n <= 0 || (size_t)n >= sizeof(candidate)) {
        return 0;
    }

    if (realpath(candidate, out) != NULL && access(out, R_OK) == 0) {
        return 1;
    }
    if (access(candidate, R_OK) == 0) {
        int out_n = snprintf(out, out_len, "%s", candidate);
        return out_n > 0 && (size_t)out_n < out_len;
    }
    return 0;
}

int main(int argc, char* argv[]) {
    char framework_path[PATH_MAX];
    if (!resolve_framework_path(argc, argv, framework_path, sizeof(framework_path))) {
        fprintf(stderr, "Edzet Helper: unable to locate Chromium Embedded Framework.framework\n");
        return 1;
    }

    dlerror();
    void* dl = dlopen(framework_path, RTLD_LAZY | RTLD_LOCAL | RTLD_FIRST);
    if (dl == NULL) {
        const char* err = dlerror();
        fprintf(stderr, "Edzet Helper: dlopen(%s) failed: %s\n",
                framework_path, err != NULL ? err : "unknown error");
        return 1;
    }

    cef_api_hash_fn api_hash_fn = (cef_api_hash_fn)dlsym(dl, "cef_api_hash");
    cef_execute_process_fn execute_process_fn =
        (cef_execute_process_fn)dlsym(dl, "cef_execute_process");
    if (api_hash_fn == NULL || execute_process_fn == NULL) {
        fprintf(stderr, "Edzet Helper: missing required CEF symbols in %s\n", framework_path);
        dlclose(dl);
        return 1;
    }

    const char* api_hash = api_hash_fn(CEF_API_VERSION_LAST, 0);
    if (api_hash == NULL || api_hash[0] == '\0') {
        fprintf(stderr, "Edzet Helper: cef_api_hash(%d) failed\n", CEF_API_VERSION_LAST);
        dlclose(dl);
        return 1;
    }

    cef_main_args_t main_args;
    main_args.argc = argc;
    main_args.argv = argv;

    int exit_code = execute_process_fn(&main_args, NULL, NULL);
    dlclose(dl);
    return exit_code;
}
