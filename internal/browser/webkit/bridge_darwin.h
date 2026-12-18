#ifndef EDZET_WEBKIT_BRIDGE_DARWIN_H
#define EDZET_WEBKIT_BRIDGE_DARWIN_H

#include <stddef.h>
#include <stdint.h>

#define EDZET_WK_CHROME_VALUES (18 * 5)

#define EDZET_WK_WORLD_CLIENT 0
#define EDZET_WK_WORLD_PAGE   1

#define EDZET_WK_RULES_SECURITY 0
#define EDZET_WK_RULES_ADBLOCK  1

typedef struct {
    const char *tab_id;
    const char *instance_token;
    const char *url;
    const char *appearance;
    const char *custom_user_agent;
    double zoom;
    uintptr_t parent_window_handle;
    double x;
    double y;
    double width;
    double height;
    double chrome[EDZET_WK_CHROME_VALUES];
    int visible;
} edzet_wk_tab_params_t;

int edzet_wk_bridge_init(const char *store_uuid,
                         const char *automation_js,
                         const char *overlay_js,
                         const char *diagnostics_js,
                         char *err_buf,
                         size_t err_buf_len);
void edzet_wk_bridge_shutdown(void);

int edzet_wk_open_tab(const edzet_wk_tab_params_t *params,
                      char *err_buf,
                      size_t err_buf_len);
int edzet_wk_close_tab(const char *tab_id);
int edzet_wk_navigate(const char *tab_id, const char *url);
int edzet_wk_reload(const char *tab_id, int ignore_cache);
int edzet_wk_stop(const char *tab_id);
int edzet_wk_go_back(const char *tab_id);
int edzet_wk_go_forward(const char *tab_id);
int edzet_wk_set_zoom(const char *tab_id, double zoom);
int edzet_wk_set_appearance(const char *tab_id, const char *appearance);
int edzet_wk_set_custom_user_agent(const char *tab_id, const char *ua);
int edzet_wk_set_bounds(const char *tab_id,
                        double x,
                        double y,
                        double width,
                        double height,
                        const double *chrome);
int edzet_wk_set_visible(const char *tab_id, int visible);
int edzet_wk_resolve_jsdialog(const char *tab_id,
                              int accept,
                              const char *prompt_text);

void edzet_wk_call_async_js(int64_t req_id,
                            const char *tab_id,
                            int world,
                            const char *script,
                            const char *args_json);
void edzet_wk_capture_snapshot(int64_t req_id,
                               const char *tab_id,
                               int quality,
                               int max_width,
                               int max_height);
void edzet_wk_capture_screenshot(int64_t req_id,
                                 const char *tab_id,
                                 int format,
                                 int quality,
                                 int has_rect,
                                 double x,
                                 double y,
                                 double width,
                                 double height);
void edzet_wk_find_in_page(int64_t req_id,
                           const char *tab_id,
                           const char *query,
                           int forward,
                           int match_case);
void edzet_wk_get_cookies(int64_t req_id);
void edzet_wk_clear_browsing_data(int64_t req_id);
void edzet_wk_set_content_rules(int64_t req_id,
                                int kind,
                                const char *identifier,
                                const char *rules_json);

// Go-exported callbacks implemented in backend_darwin.go.
extern int edzetWKGoOnBeforeNavigate(char *tabID,
                                     char *token,
                                     char *url,
                                     int isMainFrame,
                                     int isUserGesture,
                                     int targetFrameNil);
extern void edzetWKGoOnPopup(char *tabID,
                             char *token,
                             char *url,
                             int isUserGesture);
extern void edzetWKGoOnURLChange(char *tabID, char *token, char *url);
extern void edzetWKGoOnTitleChange(char *tabID, char *token, char *title);
extern void edzetWKGoOnLoadingChange(char *tabID,
                                     char *token,
                                     int isLoading,
                                     int canGoBack,
                                     int canGoForward);
extern void edzetWKGoOnLoadError(char *tabID,
                                 char *token,
                                 int errorCode,
                                 char *errorText,
                                 char *failedURL);
extern void edzetWKGoOnProcessTerminated(char *tabID, char *token);
extern void edzetWKGoOnJSDialog(char *tabID,
                                char *token,
                                char *originURL,
                                char *dialogType,
                                char *message,
                                char *defaultPrompt);
extern void edzetWKGoOnContextMenuAddNote(char *tabID, char *token, int x, int y);
extern void edzetWKGoOnScriptMessage(char *tabID,
                                     char *token,
                                     char *channel,
                                     char *payload);
extern int edzetWKGoOnBeforeDownload(char *tabID,
                                     char *token,
                                     char *downloadURL,
                                     char *suggestedName,
                                     char *destPathBuf,
                                     size_t destPathBufLen);
extern void edzetWKGoOnDownloadUpdated(char *tabID,
                                       char *token,
                                       char *fullPath,
                                       char *state,
                                       int64_t receivedBytes);
extern void edzetWKGoOnAsyncResult(int64_t reqID,
                                   int ok,
                                   void *data,
                                   size_t dataLen,
                                   char *errMsg);

#endif // EDZET_WEBKIT_BRIDGE_DARWIN_H
