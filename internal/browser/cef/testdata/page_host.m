#import "page_host_darwin.h"
#import <QuartzCore/QuartzCore.h>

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

// A detached view hierarchy only. No application, window, WebKit or CEF.
int main(void) {
    @autoreleasepool {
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
    }
}
