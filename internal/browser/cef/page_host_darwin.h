#import <Cocoa/Cocoa.h>
#import "bridge_darwin.h"

// Keep Chromium in a layer-backed host. Both AppKit hit testing and the
// compositor use the same path, exposing only the trusted Wails controls.
@interface EdzetPageHost : NSView
@property(nonatomic, assign, readonly) BOOL authorizedFocus;
- (void)applyFrame:(NSRect)frame child:(NSView *)child visible:(BOOL)visible chrome:(const double *)chrome;
- (void)updateChrome:(const double *)chrome;
- (void)noteUserMouseDownAtEventTimestamp:(NSTimeInterval)timestamp;
- (void)clearAuthorizedFocus;
+ (void)clearAuthorizedFocusInViewTree:(NSView *)root except:(EdzetPageHost *)keepHost;
- (BOOL)containsResponder:(NSResponder *)responder;
- (BOOL)hasRecentUserPointerActivation;
- (BOOL)hasRecentUserPointerActivationForEvent:(NSEvent *)ev;
- (BOOL)allowsFocusTransfer;
- (BOOL)allowsFocusTransferForEvent:(NSEvent *)ev;
- (BOOL)allowsNavigationFocus;
- (BOOL)shouldRejectGotFocus;
- (BOOL)shouldRejectGotFocusForEvent:(NSEvent *)ev;
- (void)restoreSiblingWebViewFocus;
@end
