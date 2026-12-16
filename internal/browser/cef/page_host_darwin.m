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
}

// Windowed CEF owns the child hierarchy and its compositor. Resize only our
// host and let AppKit resize the child. Never invalidate Chromium's layers.
- (void)applyFrame:(NSRect)frame child:(NSView *)child visible:(BOOL)visible chrome:(const double *)chrome {
    if (!visible) {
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
        return nil;
    }
    return [super hitTest:point];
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
