#import "page_host_darwin.h"
#import <QuartzCore/QuartzCore.h>

@implementation EdzetPageHost
- (NSView *)hitTest:(NSPoint)point {
    CAShapeLayer *mask = (CAShapeLayer *)self.layer.mask;
    if (mask && !CGPathContainsPoint(mask.path, NULL, [self convertPoint:point fromView:self.superview], true)) {
        return nil;
    }
    return [super hitTest:point];
}
- (void)updateChrome:(const double *)chrome {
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
    CAShapeLayer *mask = nil;
    if (clipped) {
        mask = [CAShapeLayer layer];
        mask.frame = self.bounds;
        mask.contentsScale = self.window.backingScaleFactor ?: 1;
        mask.fillRule = kCAFillRuleEvenOdd;
        mask.path = path;
    }
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    self.layer.mask = mask;
    [CATransaction commit];
    CGPathRelease(path);
}
@end
