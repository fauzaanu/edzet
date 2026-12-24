#ifndef EDZET_WEBKIT_WKTEST_DARWIN_H
#define EDZET_WEBKIT_WKTEST_DARWIN_H

#include <stddef.h>
#include <stdint.h>

uintptr_t edzet_wk_test_init_headless(void);
void edzet_wk_test_pump_once(void);
void edzet_wk_test_wake_main(void);
void edzet_wk_test_cleanup_headless(void);
int edzet_wk_test_default_store_has_cookie(const char *cookie_name);
int edzet_wk_test_has_custom_ua(const char *tab_id, char *buf, size_t buf_len);
int edzet_wk_test_focus_sibling_chat_view(void);
int edzet_wk_test_sibling_chat_view_is_first_responder(void);
int edzet_wk_test_sibling_chat_view_resign_count(void);
int edzet_wk_test_try_focus_tab(const char *tab_id, int simulate_user_click);
int edzet_wk_test_try_focus_tab_after_click_followup(const char *tab_id);

#endif // EDZET_WEBKIT_WKTEST_DARWIN_H
