//go:build darwin && cgo

#import "testsupport_darwin.h"

#import <AppKit/AppKit.h>
#import <CoreFoundation/CoreFoundation.h>
#import <WebKit/WebKit.h>
#import <dispatch/dispatch.h>
#import <stdio.h>

static NSWindow *g_wk_test_window = nil;

// Initializes AppKit strictly headlessly (NSApplicationActivationPolicyProhibited)
// and creates an unshown offscreen borderless NSWindow solely for WKWebView layout.
// NEVER calls makeKeyAndOrderFront: or orderFront:.
uintptr_t edzet_wk_test_init_headless(void) {
    [NSApplication sharedApplication];
    [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
    NSRect rect = NSMakeRect(-10000, -10000, 900, 700);
    g_wk_test_window = [[NSWindow alloc] initWithContentRect:rect
                                                   styleMask:NSWindowStyleMaskBorderless
                                                     backing:NSBackingStoreBuffered
                                                       defer:NO];
    g_wk_test_window.releasedWhenClosed = NO;
    return (uintptr_t)(__bridge void *)g_wk_test_window;
}

void edzet_wk_test_pump_once(void) {
    @autoreleasepool {
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.02, false);
    }
}

void edzet_wk_test_wake_main(void) {
    CFRunLoopStop(CFRunLoopGetMain());
}

void edzet_wk_test_cleanup_headless(void) {
    if (g_wk_test_window != nil) {
        [g_wk_test_window close];
        g_wk_test_window = nil;
    }
}

// Checks whether a cookie with the given name exists in WKWebsiteDataStore.defaultDataStore
// (used to assert Wails UI defaultDataStore isolation).
int edzet_wk_test_default_store_has_cookie(const char *cookie_name) {
    if (cookie_name == NULL) return 0;
    NSString *target = [NSString stringWithUTF8String:cookie_name];
    __block int found = 0;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    dispatch_async(dispatch_get_main_queue(), ^{
        [[WKWebsiteDataStore defaultDataStore].httpCookieStore getAllCookies:^(NSArray<NSHTTPCookie *> *cookies) {
            for (NSHTTPCookie *c in cookies) {
                if ([c.name isEqualToString:target]) {
                    found = 1;
                    break;
                }
            }
            dispatch_semaphore_signal(sem);
        }];
    });
    dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC));
    return found;
}

// Inspects customUserAgent of an open EdzetWKWebView tab for testing.
int edzet_wk_test_has_custom_ua(const char *tab_id, char *buf, size_t buf_len) {
    if (buf && buf_len > 0) buf[0] = '\0';
    if (tab_id == NULL) return 0;
    NSString *target = [NSString stringWithUTF8String:tab_id];
    __block int isSet = 0;
    __block NSString *uaVal = nil;
    dispatch_sync(dispatch_get_main_queue(), ^{
        if (g_wk_test_window == nil) return;
        for (NSView *host in g_wk_test_window.contentView.subviews) {
            for (NSView *child in host.subviews) {
                if ([child isKindOfClass:[WKWebView class]]) {
                    WKWebView *wv = (WKWebView *)child;
                    if ([wv respondsToSelector:NSSelectorFromString(@"edzetTabID")]) {
                        NSString *tid = [wv valueForKey:@"edzetTabID"];
                        if ([tid isEqualToString:target]) {
                            uaVal = wv.customUserAgent;
                            isSet = (uaVal != nil && uaVal.length > 0) ? 1 : 0;
                            return;
                        }
                    }
                }
            }
        }
    });
    if (isSet && uaVal && buf && buf_len > 0) {
        snprintf(buf, buf_len, "%s", uaVal.UTF8String);
    }
    return isSet;
}
