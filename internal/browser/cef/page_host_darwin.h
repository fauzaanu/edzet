#import <Cocoa/Cocoa.h>
#import "bridge_darwin.h"

// Keep Chromium in a layer-backed host. Both AppKit hit testing and the
// compositor use the same path, exposing only the trusted Wails controls.
@interface EdzetPageHost : NSView
- (void)applyFrame:(NSRect)frame child:(NSView *)child visible:(BOOL)visible chrome:(const double *)chrome;
- (void)updateChrome:(const double *)chrome;
@end
