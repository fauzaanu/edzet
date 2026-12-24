//go:build darwin && cgo

#import "wktest_darwin.h"

#import <AppKit/AppKit.h>
#import <CoreFoundation/CoreFoundation.h>
#import <WebKit/WebKit.h>
#import <dispatch/dispatch.h>
#import <stdio.h>

static NSWindow *g_wk_test_window = nil;

@interface EdzetWKTestChatView : NSView
@property(nonatomic, assign) int resignCount;
@end
@implementation EdzetWKTestChatView
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)resignFirstResponder {
    self.resignCount++;
    return [super resignFirstResponder];
}
@end

@interface NSView (EdzetWKTestHost)
- (void)noteUserMouseDownAtEventTimestamp:(NSTimeInterval)timestamp;
@end

static EdzetWKTestChatView *g_wk_test_chat_view = nil;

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
    if (g_wk_test_chat_view != nil) {
        [g_wk_test_chat_view removeFromSuperview];
        g_wk_test_chat_view = nil;
    }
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

int edzet_wk_test_focus_sibling_chat_view(void) {
    __block int ok = 0;
    dispatch_sync(dispatch_get_main_queue(), ^{
        if (g_wk_test_window == nil) return;
        if (g_wk_test_chat_view == nil) {
            g_wk_test_chat_view = [[EdzetWKTestChatView alloc] initWithFrame:g_wk_test_window.contentView.bounds];
            [g_wk_test_window.contentView addSubview:g_wk_test_chat_view positioned:NSWindowBelow relativeTo:nil];
        }
        g_wk_test_chat_view.resignCount = 0;
        ok = [g_wk_test_window makeFirstResponder:g_wk_test_chat_view] ? 1 : 0;
        g_wk_test_chat_view.resignCount = 0;
    });
    return ok;
}

int edzet_wk_test_sibling_chat_view_resign_count(void) {
    __block int count = 0;
    dispatch_sync(dispatch_get_main_queue(), ^{
        if (g_wk_test_chat_view != nil) count = g_wk_test_chat_view.resignCount;
    });
    return count;
}

int edzet_wk_test_sibling_chat_view_is_first_responder(void) {
    __block int active = 0;
    dispatch_sync(dispatch_get_main_queue(), ^{
        if (g_wk_test_window == nil || g_wk_test_chat_view == nil) return;
        active = (g_wk_test_window.firstResponder == g_wk_test_chat_view) ? 1 : 0;
    });
    return active;
}

int edzet_wk_test_try_focus_tab(const char *tab_id, int simulate_user_click) {
    if (tab_id == NULL) return 0;
    NSString *target = [NSString stringWithUTF8String:tab_id];
    __block int focused = 0;
    dispatch_sync(dispatch_get_main_queue(), ^{
        if (g_wk_test_window == nil) return;
        for (NSView *host in g_wk_test_window.contentView.subviews) {
            for (NSView *child in host.subviews) {
                if ([child isKindOfClass:[WKWebView class]] &&
                    [child respondsToSelector:NSSelectorFromString(@"edzetTabID")]) {
                    NSString *tid = [child valueForKey:@"edzetTabID"];
                    if ([tid isEqualToString:target]) {
                        if (simulate_user_click != 0 &&
                            [host respondsToSelector:@selector(noteUserMouseDownAtEventTimestamp:)]) {
                            [(id)host noteUserMouseDownAtEventTimestamp:0.0];
                        }
                        [g_wk_test_window makeFirstResponder:child];
                        NSResponder *fr = g_wk_test_window.firstResponder;
                        focused = (fr == child || ([fr isKindOfClass:[NSView class]] && [(NSView *)fr isDescendantOf:host])) ? 1 : 0;
                        return;
                    }
                }
            }
        }
    });
    return focused;
}

int edzet_wk_test_try_focus_tab_after_click_followup(const char *tab_id) {
    if (tab_id == NULL) return 0;
    NSString *target = [NSString stringWithUTF8String:tab_id];
    __block int focused = 0;
    dispatch_sync(dispatch_get_main_queue(), ^{
        if (g_wk_test_window == nil) return;
        for (NSView *host in g_wk_test_window.contentView.subviews) {
            for (NSView *child in host.subviews) {
                if ([child isKindOfClass:[WKWebView class]] &&
                    [child respondsToSelector:NSSelectorFromString(@"edzetTabID")]) {
                    NSString *tid = [child valueForKey:@"edzetTabID"];
                    if ([tid isEqualToString:target]) {
                        NSPoint centerInHost = NSMakePoint(NSMidX(host.bounds), NSMidY(host.bounds));
                        NSPoint locInWin = [host convertPoint:centerInHost toView:nil];
                        NSTimeInterval ts = [[NSProcessInfo processInfo] systemUptime];

                        NSEvent *down = [NSEvent mouseEventWithType:NSEventTypeLeftMouseDown
                                                           location:locInWin
                                                      modifierFlags:0
                                                          timestamp:ts
                                                       windowNumber:g_wk_test_window.windowNumber
                                                            context:nil
                                                        eventNumber:1
                                                         clickCount:1
                                                           pressure:1.0];
                        [NSApp postEvent:down atStart:YES];
                        [NSApp nextEventMatchingMask:NSEventMaskLeftMouseDown
                                           untilDate:[NSDate dateWithTimeIntervalSinceNow:0.1]
                                              inMode:NSDefaultRunLoopMode
                                             dequeue:YES];
                        NSPoint locInParent = [g_wk_test_window.contentView convertPoint:locInWin fromView:nil];
                        [g_wk_test_window.contentView hitTest:locInParent];

                        NSEvent *moved = [NSEvent mouseEventWithType:NSEventTypeMouseMoved
                                                            location:NSMakePoint(locInWin.x + 2, locInWin.y + 2)
                                                       modifierFlags:0
                                                           timestamp:ts + 0.02
                                                        windowNumber:g_wk_test_window.windowNumber
                                                             context:nil
                                                         eventNumber:2
                                                          clickCount:0
                                                            pressure:0.0];
                        [NSApp postEvent:moved atStart:YES];
                        [NSApp nextEventMatchingMask:NSEventMaskMouseMoved
                                           untilDate:[NSDate dateWithTimeIntervalSinceNow:0.1]
                                              inMode:NSDefaultRunLoopMode
                                             dequeue:YES];

                        NSEvent *up = [NSEvent mouseEventWithType:NSEventTypeLeftMouseUp
                                                         location:NSMakePoint(locInWin.x + 2, locInWin.y + 2)
                                                    modifierFlags:0
                                                        timestamp:ts + 0.04
                                                     windowNumber:g_wk_test_window.windowNumber
                                                          context:nil
                                                      eventNumber:3
                                                       clickCount:1
                                                         pressure:0.0];
                        [NSApp postEvent:up atStart:YES];
                        [NSApp nextEventMatchingMask:NSEventMaskLeftMouseUp
                                           untilDate:[NSDate dateWithTimeIntervalSinceNow:0.1]
                                              inMode:NSDefaultRunLoopMode
                                             dequeue:YES];

                        [g_wk_test_window makeFirstResponder:child];
                        NSResponder *fr = g_wk_test_window.firstResponder;
                        focused = (fr == child || ([fr isKindOfClass:[NSView class]] && [(NSView *)fr isDescendantOf:host])) ? 1 : 0;
                        return;
                    }
                }
            }
        }
    });
    return focused;
}
