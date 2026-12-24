#import "page_host_darwin.h"
#import <QuartzCore/QuartzCore.h>

static NSComparisonResult frontmost(NSView *a, NSView *b, void *context) {
    NSView *host = (__bridge NSView *)context;
    if (a == b) return NSOrderedSame;
    if (a == host) return NSOrderedDescending;
    if (b == host) return NSOrderedAscending;
    return NSOrderedSame;
}

@implementation EdzetPageHost {
    double _chrome[EDZET_CHROME_VALUES];
    NSRect _maskBounds;
    CGFloat _maskScale;
    BOOL _hasUserMouseDown;
    BOOL _authorizedFocus;
    CFTimeInterval _lastUserMouseDownTime;
    NSTimeInterval _lastUserMouseDownEventTimestamp;
}

static BOOL edzetIsMouseDownEvent(NSEvent *ev) {
    if (ev == nil) return NO;
    NSEventType type = ev.type;
    return type == NSEventTypeLeftMouseDown ||
           type == NSEventTypeRightMouseDown ||
           type == NSEventTypeOtherMouseDown;
}

static BOOL edzetIsKeyEvent(NSEvent *ev) {
    if (ev == nil) return NO;
    NSEventType type = ev.type;
    return type == NSEventTypeKeyDown ||
           type == NSEventTypeKeyUp;
}

- (BOOL)authorizedFocus {
    return _authorizedFocus;
}

- (void)noteUserMouseDownAtEventTimestamp:(NSTimeInterval)timestamp {
    _hasUserMouseDown = YES;
    _authorizedFocus = YES;
    _lastUserMouseDownTime = CACurrentMediaTime();
    _lastUserMouseDownEventTimestamp = timestamp;
}

- (void)clearAuthorizedFocus {
    _authorizedFocus = NO;
    _hasUserMouseDown = NO;
}

+ (void)clearAuthorizedFocusInViewTree:(NSView *)root except:(EdzetPageHost *)keepHost {
    if (root == nil) return;
    if ([root isKindOfClass:[EdzetPageHost class]]) {
        EdzetPageHost *host = (EdzetPageHost *)root;
        if (host != keepHost) {
            [host clearAuthorizedFocus];
        }
        return;
    }
    for (NSView *sub in root.subviews) {
        [self clearAuthorizedFocusInViewTree:sub except:keepHost];
    }
}

- (BOOL)containsResponder:(NSResponder *)responder {
    if (![responder isKindOfClass:[NSView class]]) return NO;
    NSView *view = (NSView *)responder;
    return view == self || [view isDescendantOf:self];
}

- (BOOL)allowsNavigationFocus {
    if (self.hidden) return NO;
    NSWindow *win = self.window;
    return win != nil && [self containsResponder:win.firstResponder];
}

- (BOOL)shouldRejectGotFocusForEvent:(NSEvent *)ev {
    return self.hidden || (!_authorizedFocus && ![self hasRecentUserPointerActivationForEvent:ev]);
}

- (BOOL)shouldRejectGotFocus {
    return [self shouldRejectGotFocusForEvent:[NSApp currentEvent]];
}

- (BOOL)containsWindowPoint:(NSPoint)pointInWindow {
    NSPoint inSelf = [self convertPoint:pointInWindow fromView:nil];
    if (!NSPointInRect(inSelf, self.bounds)) return NO;
    CAShapeLayer *mask = (CAShapeLayer *)self.layer.mask;
    return !mask || CGPathContainsPoint(mask.path, NULL, inSelf, true);
}

- (BOOL)hasRecentUserPointerActivationForEvent:(NSEvent *)ev {
    if (self.hidden) return NO;
    NSWindow *win = self.window;
    if (win != nil && ev != nil && ev.window == win && edzetIsMouseDownEvent(ev)) {
        if ([self containsWindowPoint:ev.locationInWindow]) {
            [self noteUserMouseDownAtEventTimestamp:ev.timestamp];
            return YES;
        }
        [self clearAuthorizedFocus];
        return NO;
    }
    if (!_hasUserMouseDown) return NO;
    CFTimeInterval age = CACurrentMediaTime() - _lastUserMouseDownTime;
    if (age < 0 || age > 0.35) return NO;
    // Allow benign pointer follow-up events (MouseMoved, LeftMouseDragged, LeftMouseUp,
    // FlagsChanged, etc.) during the 350ms grace window; only reject newer user interaction
    // outside the host (mouse-down elsewhere, or key events while focus is outside the host).
    if (ev != nil && ev.timestamp > _lastUserMouseDownEventTimestamp) {
        if (edzetIsMouseDownEvent(ev)) {
            [self clearAuthorizedFocus];
            return NO;
        }
        if (edzetIsKeyEvent(ev) && (win == nil || ![self containsResponder:win.firstResponder])) {
            return NO;
        }
    }
    return YES;
}

- (BOOL)hasRecentUserPointerActivation {
    return [self hasRecentUserPointerActivationForEvent:[NSApp currentEvent]];
}

- (BOOL)allowsFocusTransferForEvent:(NSEvent *)ev {
    if (self.hidden) return NO;
    NSWindow *win = self.window;
    if (win != nil && [self containsResponder:win.firstResponder]) {
        return YES;
    }
    if ([self hasRecentUserPointerActivationForEvent:ev]) {
        return YES;
    }
    _authorizedFocus = NO;
    return NO;
}

- (BOOL)allowsFocusTransfer {
    return [self allowsFocusTransferForEvent:[NSApp currentEvent]];
}

- (void)restoreSiblingWebViewFocus {
    NSWindow *win = self.window;
    NSView *parent = self.superview;
    if (win == nil || parent == nil) return;
    [self clearAuthorizedFocus];
    for (NSView *sibling in parent.subviews) {
        if (sibling == self || sibling.hidden) continue;
        if ([sibling isKindOfClass:[EdzetPageHost class]]) continue;
        NSString *siblingClass = NSStringFromClass([sibling class]);
        if ([siblingClass isEqualToString:@"EdzetWKPageHost"] ||
            [siblingClass isEqualToString:@"EdzetWKWebView"]) continue;
        if ([siblingClass containsString:@"WKWebView"]) {
            [win makeFirstResponder:sibling];
            return;
        }
        for (NSView *sub in sibling.subviews) {
            if (sub.hidden) continue;
            NSString *subClass = NSStringFromClass([sub class]);
            if ([subClass isEqualToString:@"EdzetWKPageHost"] ||
                [subClass isEqualToString:@"EdzetWKWebView"]) continue;
            if ([subClass containsString:@"WKWebView"]) {
                [win makeFirstResponder:sub];
                return;
            }
        }
    }
}

// Windowed CEF owns the child hierarchy and its compositor. Resize only our
// host and let AppKit resize the child. Never invalidate Chromium's layers.
- (void)applyFrame:(NSRect)frame child:(NSView *)child visible:(BOOL)visible chrome:(const double *)chrome {
    if (!visible) {
        [self clearAuthorizedFocus];
        if (!self.hidden) self.hidden = YES;
        return; // The bridge retains the latest geometry until the next show.
    }
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    if (self.hidden && self.superview.subviews.lastObject != self) {
        [self.superview sortSubviewsUsingFunction:frontmost context:(__bridge void *)self];
    }
    NSAutoresizingMaskOptions fill = NSViewWidthSizable | NSViewHeightSizable;
    if (child.autoresizingMask != fill) child.autoresizingMask = fill;
    if (!NSIsEmptyRect(frame) && !NSEqualRects(self.frame, frame)) self.frame = frame;
    if (!NSEqualRects(child.frame, self.bounds)) child.frame = self.bounds;
    [self updateChrome:chrome];
    if (child.hidden) child.hidden = NO;
    if (self.hidden) self.hidden = NO;
    [CATransaction commit];
}

- (void)viewDidChangeBackingProperties {
    [super viewDidChangeBackingProperties];
    if (self.layer.mask) [self updateChrome:_chrome];
}

- (NSView *)hitTest:(NSPoint)point {
    CAShapeLayer *mask = (CAShapeLayer *)self.layer.mask;
    if (mask && !CGPathContainsPoint(mask.path, NULL, [self convertPoint:point fromView:self.superview], true)) {
        NSEvent *ev = [NSApp currentEvent];
        if (ev != nil && ev.window == self.window && edzetIsMouseDownEvent(ev) &&
            ![self containsWindowPoint:ev.locationInWindow]) {
            [self clearAuthorizedFocus];
        }
        return nil;
    }
    NSView *hit = [super hitTest:point];
    NSEvent *ev = [NSApp currentEvent];
    if (hit != nil) {
        if (ev != nil && ev.window == self.window && edzetIsMouseDownEvent(ev)) {
            [self noteUserMouseDownAtEventTimestamp:ev.timestamp];
        }
    } else if (ev != nil && ev.window == self.window && edzetIsMouseDownEvent(ev) &&
               ![self containsWindowPoint:ev.locationInWindow]) {
        [self clearAuthorizedFocus];
    }
    return hit;
}
- (void)updateChrome:(const double *)chrome {
    CGFloat scale = self.window.backingScaleFactor ?: 1;
    if (NSEqualRects(_maskBounds, self.bounds) && _maskScale == scale &&
        memcmp(_chrome, chrome, sizeof(_chrome)) == 0) return;
    _maskBounds = self.bounds;
    _maskScale = scale;
    if (chrome != _chrome) memcpy(_chrome, chrome, sizeof(_chrome));

    CGMutablePathRef path = CGPathCreateMutable();
    CGPathAddRect(path, NULL, self.bounds);
    BOOL clipped = NO;
    for (int i = 0; i < EDZET_CHROME_VALUES; i += 5) {
        CGRect rect = CGRectMake(chrome[i], NSHeight(self.bounds) - chrome[i+1] - chrome[i+3],
                                 chrome[i+2], chrome[i+3]);
        if (!CGRectIntersectsRect(rect, self.bounds)) continue;
        CGFloat radius = chrome[i+4];
        CGPathAddRoundedRect(path, NULL, rect, radius, radius);
        clipped = YES;
    }
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    CAShapeLayer *mask = (CAShapeLayer *)self.layer.mask;
    if (clipped) {
        if (!mask) {
            mask = [CAShapeLayer layer];
            mask.fillRule = kCAFillRuleEvenOdd;
            self.layer.mask = mask;
        }
        mask.frame = self.bounds;
        mask.contentsScale = scale;
        mask.path = path;
    } else if (mask) {
        self.layer.mask = nil;
    }
    [CATransaction commit];
    CGPathRelease(path);
}
@end
