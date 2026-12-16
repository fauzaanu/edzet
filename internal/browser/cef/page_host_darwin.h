#import <Cocoa/Cocoa.h>
#import "bridge_darwin.h"

// Keep Chromium in a layer-backed host. Both AppKit hit testing and the
// compositor use the same path, exposing only the trusted Wails controls.
@interface EdzetPageHost : NSView
- (void)updateChrome:(const double *)chrome;
@end
