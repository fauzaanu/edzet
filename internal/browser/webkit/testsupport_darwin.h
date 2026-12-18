#ifndef EDZET_WEBKIT_TESTSUPPORT_DARWIN_H
#define EDZET_WEBKIT_TESTSUPPORT_DARWIN_H

#include <stddef.h>
#include <stdint.h>

uintptr_t edzet_wk_test_init_headless(void);
void edzet_wk_test_pump_once(void);
void edzet_wk_test_wake_main(void);
void edzet_wk_test_cleanup_headless(void);
int edzet_wk_test_default_store_has_cookie(const char *cookie_name);
int edzet_wk_test_has_custom_ua(const char *tab_id, char *buf, size_t buf_len);

#endif // EDZET_WEBKIT_TESTSUPPORT_DARWIN_H
