#ifndef EDZET_CEF_BRIDGE_DARWIN_H
#define EDZET_CEF_BRIDGE_DARWIN_H

#include <stddef.h>
#include <stdint.h>

#define EDZET_CHROME_VALUES (18 * 5)

typedef struct {
    const char *runtime_dir;
    const char *framework_dir;
    const char *helper_path;
    const char *root_cache_path;
    const char *user_agent;
    int remote_debugging_port;
} edzet_cef_bridge_init_params_t;

typedef struct {
    const char *tab_id;
    const char *profile_id;
    const char *cache_path;
    int ephemeral;
    const char *url;
    uintptr_t parent_window_handle;
    double x;
    double y;
    double width;
    double height;
    double chrome[EDZET_CHROME_VALUES];
    int visible;
} edzet_cef_bridge_tab_params_t;

int edzet_cef_bridge_init(uintptr_t runtime_handle,
                          const edzet_cef_bridge_init_params_t *params,
                          char *err_buf,
                          size_t err_buf_len);
void edzet_cef_bridge_shutdown(void);

int edzet_cef_bridge_open_tab(const edzet_cef_bridge_tab_params_t *params,
                              char *err_buf,
                              size_t err_buf_len);
int edzet_cef_bridge_close_tab(const char *tab_id);
int edzet_cef_bridge_navigate(const char *tab_id, const char *url);
int edzet_cef_bridge_go_back(const char *tab_id);
int edzet_cef_bridge_go_forward(const char *tab_id);
int edzet_cef_bridge_reload(const char *tab_id, int ignore_cache);
int edzet_cef_bridge_stop(const char *tab_id);
int edzet_cef_bridge_set_zoom(const char *tab_id, double zoom_level);
int edzet_cef_bridge_set_muted(const char *tab_id, int muted);
int edzet_cef_bridge_find(const char *tab_id,
                          const char *query,
                          int forward,
                          int match_case,
                          int find_next);
int edzet_cef_bridge_stop_find(const char *tab_id, int clear_selection);
int edzet_cef_bridge_set_bounds(const char *tab_id,
                                double x,
                                double y,
                                double width,
                                double height, const double *chrome);
int edzet_cef_bridge_set_visible(const char *tab_id, int visible);
int edzet_cef_bridge_resolve_jsdialog(const char *tab_id,
                                      int accept,
                                      const char *prompt_text);
void edzet_cef_bridge_clear_profile(const char *profile_id);

// Go-exported callbacks implemented in bridge_darwin.go.
extern void edzetGoOnAfterCreated(char *tabID, int browserID, uintptr_t viewHandle);
extern void edzetGoOnBeforeClose(char *tabID);
extern void edzetGoOnAddressChange(char *tabID, char *url);
extern void edzetGoOnTitleChange(char *tabID, char *title);
extern void edzetGoOnFaviconChange(char *tabID, char *faviconURL);
extern void edzetGoOnFullscreenChange(char *tabID, int fullscreen);
extern void edzetGoOnLoadingStateChange(char *tabID,
                                        int isLoading,
                                        int canGoBack,
                                        int canGoForward);
extern void edzetGoOnLoadError(char *tabID,
                               int errorCode,
                               char *errorText,
                               char *failedURL);
extern int edzetGoOnBeforeBrowse(char *tabID,
                                 char *url,
                                 int isMainFrame,
                                 int userGesture,
                                 int isRedirect);
extern int edzetGoOnBeforeResourceLoad(char *tabID, char *url, char *resourceType);
extern int edzetGoOnBeforePopup(char *tabID,
                                char *targetURL,
                                int disposition,
                                int userGesture);
extern void edzetGoOnRenderProcessTerminated(char *tabID,
                                             int status,
                                             int errorCode,
                                             char *errorText);
extern void edzetGoOnFindResult(char *tabID,
                                int count,
                                int activeMatch,
                                int finalUpdate);
extern void edzetGoOnJSDialog(char *tabID,
                              char *originURL,
                              int dialogType,
                              char *message,
                              char *defaultPrompt);
extern void edzetGoOnDialogClosed(char *tabID);
extern void edzetGoOnContextMenuAddNote(char *tabID, int x, int y);
extern int edzetGoOnBeforeDownload(char *tabID,
                                   char *downloadURL,
                                   char *originalURL,
                                   char *suggestedName,
                                   char *mimeType,
                                   char *destPathBuf,
                                   size_t destPathBufLen);
extern void edzetGoOnDownloadUpdated(char *tabID,
                                     char *fullPath,
                                     char *state,
                                     int64_t receivedBytes);

#endif // EDZET_CEF_BRIDGE_DARWIN_H
