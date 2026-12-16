#import "page_host_darwin.h"
#import <QuartzCore/QuartzCore.h>

// A detached view hierarchy only. No application, window, WebKit or CEF.
int main(void) {
    @autoreleasepool {
        NSView *root = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 1000, 800)];
        NSView *shell = [[NSView alloc] initWithFrame:root.bounds];
        [root addSubview:shell];
        EdzetPageHost *host = [[EdzetPageHost alloc] initWithFrame:NSMakeRect(20, 50, 740, 586)];
        host.wantsLayer = YES;
        [root addSubview:host];
        NSView *page = [[NSView alloc] initWithFrame:host.bounds];
        [host addSubview:page];

        NSView *(^hit)(int, int) = ^NSView *(int x, int y) {
            return [root hitTest:NSMakePoint(20 + x, 50 + 586 - y)];
        };
        double clips[10] = {8, 27, 72, 414, 20, 80, 95, 228, 88, 14};
        [host updateChrome:clips];
        assert(host.layer.mask);
        assert(hit(30, 55) == shell);
        assert(hit(90, 120) == shell);
        assert(hit(9, 28) == page); // Outside the rounded corner.
        assert(hit(30, 531) == page);
        assert(hit(310, 120) == page);

        double moved[10] = {692, 411, 40, 40, 20};
        [host updateChrome:moved];
        assert(hit(30, 55) == page);
        assert(hit(712, 431) == shell);
        double empty[10] = {0};
        [host updateChrome:empty];
        assert(!host.layer.mask);
        assert(hit(712, 431) == page);
    }
}
