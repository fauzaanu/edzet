#import "page_host_darwin.h"
#import <QuartzCore/QuartzCore.h>
#import <objc/runtime.h>

@interface MeasuredHost : EdzetPageHost
@property int frames;
@property int paints;
@end
@implementation MeasuredHost
- (void)setFrame:(NSRect)frame {
    self.frames++;
    [super setFrame:frame];
}
- (void)setNeedsDisplay:(BOOL)dirty {
    if (dirty) self.paints++;
    [super setNeedsDisplay:dirty];
}
@end

@interface FocusableTestView : NSView
@end
@implementation FocusableTestView
- (BOOL)acceptsFirstResponder { return YES; }
@end

@interface EdzetWKPageHost : NSView
@end
@implementation EdzetWKPageHost
- (BOOL)acceptsFirstResponder { return YES; }
@end

@interface EdzetWKWebView : NSView
@end
@implementation EdzetWKWebView
- (BOOL)acceptsFirstResponder { return YES; }
@end

@interface FakeWailsWKWebView : NSView
@end
@implementation FakeWailsWKWebView
- (BOOL)acceptsFirstResponder { return YES; }
@end

static BOOL test_swizzled_makeFirstResponder(id self, SEL _cmd, NSResponder *aResponder) {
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
    SEL origSel = @selector(test_orig_makeFirstResponder:);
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

static void install_test_make_first_responder_guard(void) {
    Class winClass = [NSWindow class];
    SEL origSel = @selector(makeFirstResponder:);
    SEL swizzledSel = @selector(test_orig_makeFirstResponder:);
    Method origMethod = class_getInstanceMethod(winClass, origSel);
    assert(origMethod != NULL);
    assert(class_addMethod(winClass, swizzledSel, (IMP)test_swizzled_makeFirstResponder, method_getTypeEncoding(origMethod)));
    Method swizzledMethod = class_getInstanceMethod(winClass, swizzledSel);
    assert(swizzledMethod != NULL);
    method_exchangeImplementations(origMethod, swizzledMethod);
}

static NSEvent *makeMouseEvent(NSEventType type, NSPoint loc, NSTimeInterval ts, NSInteger winNum) {
    return [NSEvent mouseEventWithType:type
                              location:loc
                         modifierFlags:0
                             timestamp:ts
                          windowNumber:winNum
                               context:nil
                           eventNumber:1
                            clickCount:1
                              pressure:(type == NSEventTypeLeftMouseDown ? 1.0 : 0.0)];
}

static NSEvent *makeKeyEvent(NSEventType type, NSTimeInterval ts, NSInteger winNum) {
    return [NSEvent keyEventWithType:type
                            location:NSZeroPoint
                       modifierFlags:0
                           timestamp:ts
                        windowNumber:winNum
                             context:nil
                          characters:@"a"
         charactersIgnoringModifiers:@"a"
                           isARepeat:NO
                             keyCode:0];
}

// Strictly headless: detached view hierarchy + unshown offscreen NSWindow with
// NSApplicationActivationPolicyProhibited (never ordered front).
int main(void) {
    @autoreleasepool {
        // 1. Detached view hierarchy hit testing, clipping, and basic focus authorization.
        NSView *root = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 1000, 800)];
        NSView *shell = [[NSView alloc] initWithFrame:root.bounds];
        [root addSubview:shell];
        MeasuredHost *host = [[MeasuredHost alloc] initWithFrame:NSMakeRect(20, 50, 740, 586)];
        host.wantsLayer = YES;
        [root addSubview:host];
        NSView *page = [[NSView alloc] initWithFrame:host.bounds];
        [host addSubview:page];

        NSView *(^hit)(int, int) = ^NSView *(int x, int y) {
            return [root hitTest:NSMakePoint(20 + x, 50 + 586 - y)];
        };
        double clips[EDZET_CHROME_VALUES] = {8, 27, 120, 30, 15,
            8, 65, 228, 40, 13, 22, 108, 228, 40, 13, 36, 151, 228, 40, 13,
            8, 202, 228, 40, 13, [EDZET_CHROME_VALUES-5] = 300, 65, 260, 240, 14};
        [host updateChrome:clips];
        assert(host.layer.mask);
        assert(hit(30, 55) == shell);
        assert(hit(90, 120) == shell);
        assert(hit(9, 28) == page); // Outside the rounded corner.
        assert(hit(30, 531) == page);
        assert(hit(310, 120) == shell);
        assert(hit(100, 170) == shell);
        assert(hit(100, 222) == shell);
        assert(hit(100, 106) == page); // Between parent and child.
        assert(hit(100, 196) == page); // Between branches.
        assert(hit(20, 170) == page);  // Indented grandchild.
        assert(hit(280, 120) == page); // Before flyout.

        CAShapeLayer *mask = (CAShapeLayer *)host.layer.mask;
        CGPathRef path = CGPathRetain(mask.path);
        NSRect initial = host.frame;
        host.frames = host.paints = 0;
        for (int i = 0; i < 20; i++) {
            [host applyFrame:initial child:page visible:YES chrome:clips];
            assert(host.layer.mask == mask && mask.path == path);
        }
        CGPathRelease(path);
        assert(host.frames == 0 && host.paints == 0);
        for (int i = 1; i <= 20; i++) {
            NSRect next = NSMakeRect(20, 50-i, 740+i, 586+i);
            [host applyFrame:next child:page visible:YES chrome:clips];
            assert(host.layer.mask == mask && NSEqualRects(mask.frame, host.bounds));
            assert(page.superview == host && !host.hidden && !page.hidden);
            assert(NSEqualRects(page.frame, host.bounds));
            assert(hit(90, 120) == shell && hit(280, 120) == page);
        }
        assert(host.frames == 20 && host.paints == 0);
        [host applyFrame:initial child:page visible:YES chrome:clips];
        host.frames = 0;
        [host applyFrame:initial child:page visible:NO chrome:clips];
        assert(hit(280, 120) == shell);
        [host applyFrame:initial child:page visible:YES chrome:clips];
        assert(hit(280, 120) == page && host.frames == 0);
        assert(host.layer.mask == mask);

        double moved[EDZET_CHROME_VALUES] = {692, 411, 40, 40, 20};
        [host applyFrame:initial child:page visible:YES chrome:moved];
        assert(host.layer.mask == mask && host.frames == 0);
        assert(hit(30, 55) == page);
        assert(hit(712, 431) == shell);
        double empty[EDZET_CHROME_VALUES] = {0};
        [host updateChrome:empty];
        assert(!host.layer.mask);
        assert(hit(712, 431) == page);

        // 2. Headless offscreen NSWindow tests for real focus/event progression.
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
        install_test_make_first_responder_guard();

        NSWindow *win = [[NSWindow alloc] initWithContentRect:NSMakeRect(-10000, -10000, 1000, 800)
                                                    styleMask:NSWindowStyleMaskBorderless
                                                      backing:NSBackingStoreBuffered
                                                        defer:NO];
        win.releasedWhenClosed = NO;

        // Place EdzetWKPageHost/EdzetWKWebView BEFORE FakeWailsWKWebView so naive iteration would hit WebKit first.
        EdzetWKPageHost *wkHost = [[EdzetWKPageHost alloc] initWithFrame:NSMakeRect(20, 50, 740, 586)];
        EdzetWKWebView *wkChild = [[EdzetWKWebView alloc] initWithFrame:wkHost.bounds];
        [wkHost addSubview:wkChild];
        [win.contentView addSubview:wkHost];

        FakeWailsWKWebView *wailsUI = [[FakeWailsWKWebView alloc] initWithFrame:win.contentView.bounds];
        [win.contentView addSubview:wailsUI];

        EdzetPageHost *cefHost = [[EdzetPageHost alloc] initWithFrame:NSMakeRect(20, 50, 740, 586)];
        cefHost.wantsLayer = YES;
        FocusableTestView *cefChild = [[FocusableTestView alloc] initWithFrame:cefHost.bounds];
        [cefHost addSubview:cefChild];
        [win.contentView addSubview:cefHost];

        assert([win makeFirstResponder:wailsUI]);
        assert(win.firstResponder == wailsUI);

        // Programmatic focus & navigation focus must be denied while Wails Chat holds focus.
        assert(![cefHost allowsFocusTransfer]);
        assert(![cefHost allowsNavigationFocus]);
        assert([cefHost shouldRejectGotFocus]);
        assert(![win makeFirstResponder:cefChild]);
        assert(win.firstResponder == wailsUI);

        // User LeftMouseDown inside cefHost authorizes focus, and benign pointer follow-ups
        // (MouseMoved, LeftMouseDragged, LeftMouseUp, FlagsChanged) preserve the 350ms grace window.
        NSPoint insideWin = NSMakePoint(200, 300);
        NSPoint outsideWin = NSMakePoint(900, 300);
        NSTimeInterval t0 = 100.0;

        NSEvent *downInside = makeMouseEvent(NSEventTypeLeftMouseDown, insideWin, t0, win.windowNumber);
        assert([cefHost allowsFocusTransferForEvent:downInside]);
        assert(cefHost.authorizedFocus);

        NSEvent *movedEv = makeMouseEvent(NSEventTypeMouseMoved, NSMakePoint(204, 302), t0 + 0.02, win.windowNumber);
        assert([cefHost allowsFocusTransferForEvent:movedEv]);

        NSEvent *dragged = makeMouseEvent(NSEventTypeLeftMouseDragged, NSMakePoint(206, 304), t0 + 0.03, win.windowNumber);
        assert([cefHost allowsFocusTransferForEvent:dragged]);

        NSEvent *up = makeMouseEvent(NSEventTypeLeftMouseUp, NSMakePoint(206, 304), t0 + 0.04, win.windowNumber);
        assert([cefHost allowsFocusTransferForEvent:up]);

        NSEvent *flags = [NSEvent keyEventWithType:NSEventTypeFlagsChanged
                                          location:NSZeroPoint
                                     modifierFlags:NSEventModifierFlagShift
                                         timestamp:t0 + 0.05
                                      windowNumber:win.windowNumber
                                           context:nil
                                        characters:@""
                       charactersIgnoringModifiers:@""
                                         isARepeat:NO
                                           keyCode:56];
        assert([cefHost allowsFocusTransferForEvent:flags]);

        // Newer KeyDown while firstResponder is STILL outside cefHost (on wailsUI) must be rejected.
        NSEvent *keyWhileInChat = makeKeyEvent(NSEventTypeKeyDown, t0 + 0.06, win.windowNumber);
        assert(![cefHost allowsFocusTransferForEvent:keyWhileInChat]);

        // Re-authorize with a fresh click inside cefHost, then move focus into cefChild.
        assert([cefHost allowsFocusTransferForEvent:makeMouseEvent(NSEventTypeLeftMouseDown, insideWin, t0 + 0.10, win.windowNumber)]);
        assert([win makeFirstResponder:cefChild]);
        assert(win.firstResponder == cefChild);
        assert(cefHost.authorizedFocus);
        assert([cefHost allowsNavigationFocus]);

        // Typing inside a legitimately focused CEF view (KeyDown/KeyUp after grace window) must NEVER be ejected.
        NSEvent *keyInCEF = makeKeyEvent(NSEventTypeKeyDown, t0 + 5.0, win.windowNumber);
        assert([cefHost allowsFocusTransferForEvent:keyInCEF]);
        assert(![cefHost shouldRejectGotFocusForEvent:keyInCEF]);
        NSEvent *keyUpInCEF = makeKeyEvent(NSEventTypeKeyUp, t0 + 5.05, win.windowNumber);
        assert(![cefHost shouldRejectGotFocusForEvent:keyUpInCEF]);

        // Moving focus back to Wails Chat via makeFirstResponder: MUST clear authorizedFocus & _hasUserMouseDown.
        assert([win makeFirstResponder:wailsUI]);
        assert(win.firstResponder == wailsUI);
        assert(!cefHost.authorizedFocus);
        assert(![cefHost allowsFocusTransfer]);
        assert(![cefHost allowsNavigationFocus]);
        assert([cefHost shouldRejectGotFocus]);
        assert(![win makeFirstResponder:cefChild]);
        assert(win.firstResponder == wailsUI);

        // Mouse-down outside cefHost also immediately clears authorization.
        assert([cefHost allowsFocusTransferForEvent:makeMouseEvent(NSEventTypeLeftMouseDown, insideWin, t0 + 6.0, win.windowNumber)]);
        assert(cefHost.authorizedFocus);
        NSEvent *downOutside = makeMouseEvent(NSEventTypeLeftMouseDown, outsideWin, t0 + 6.02, win.windowNumber);
        assert(![cefHost allowsFocusTransferForEvent:downOutside]);
        assert(!cefHost.authorizedFocus);

        // restoreSiblingWebViewFocus must skip EdzetWKPageHost/EdzetWKWebView and restore FakeWailsWKWebView.
        assert([cefHost allowsFocusTransferForEvent:makeMouseEvent(NSEventTypeLeftMouseDown, insideWin, t0 + 7.0, win.windowNumber)]);
        assert([win makeFirstResponder:cefChild]);
        assert(win.firstResponder == cefChild);
        [cefHost restoreSiblingWebViewFocus];
        assert(win.firstResponder == wailsUI);
        assert(win.firstResponder != wkHost);
        assert(win.firstResponder != wkChild);
        assert(!cefHost.authorizedFocus);

        [win close];
    }
}
