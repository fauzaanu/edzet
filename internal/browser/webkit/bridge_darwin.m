//go:build darwin && cgo

#import "bridge_darwin.h"

#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>
#import <Foundation/Foundation.h>
#import <QuartzCore/QuartzCore.h>
#import <WebKit/WebKit.h>
#import <dispatch/dispatch.h>
#import <math.h>
#import <objc/runtime.h>
#import <pthread.h>
#import <stdatomic.h>
#import <stdio.h>
#import <stdlib.h>
#import <string.h>

// ---------------------------------------------------------------------------
// Geometry & cutout host view (distinct ObjC class name: EdzetWKPageHost)
// ---------------------------------------------------------------------------

static double edzet_wk_flip_y(double parent_height, int parent_is_flipped, double y, double height) {
    if (height < 0) height = 0;
    if (parent_is_flipped != 0) return y;
    return parent_height - y - height;
}

static NSRect edzet_wk_compute_frame(NSView *parent, double x, double y, double width, double height) {
    if (width < 0) width = 0;
    if (height < 0) height = 0;
    double flippedY = y;
    if (parent != nil) {
        NSRect pb = [parent bounds];
        flippedY = edzet_wk_flip_y(pb.size.height, [parent isFlipped] ? 1 : 0, y, height);
    }
    return NSMakeRect(x, flippedY, width, height);
}

static NSComparisonResult edzetWKFrontmost(NSView *a, NSView *b, void *context) {
    NSView *host = (__bridge NSView *)context;
    if (a == b) return NSOrderedSame;
    if (a == host) return NSOrderedDescending;
    if (b == host) return NSOrderedAscending;
    return NSOrderedSame;
}

@interface EdzetWKPageHost : NSView
- (void)applyFrame:(NSRect)frame child:(NSView *)child visible:(BOOL)visible chrome:(const double *)chrome;
- (void)updateChrome:(const double *)chrome;
- (void)noteUserMouseDownAtEventTimestamp:(NSTimeInterval)timestamp;
- (void)clearUserPointerActivation;
- (BOOL)allowsFocusTransfer;
- (BOOL)allowsFocusTransferForEvent:(NSEvent *)ev;
@end

@implementation EdzetWKPageHost {
    double _chrome[EDZET_WK_CHROME_VALUES];
    NSRect _maskBounds;
    CGFloat _maskScale;
    BOOL _hasUserMouseDown;
    CFTimeInterval _lastUserMouseDownTime;
    NSTimeInterval _lastUserMouseDownEventTimestamp;
}

static BOOL edzetWKIsMouseDownEvent(NSEvent *ev) {
    if (ev == nil) return NO;
    NSEventType type = ev.type;
    return type == NSEventTypeLeftMouseDown ||
           type == NSEventTypeRightMouseDown ||
           type == NSEventTypeOtherMouseDown;
}

static BOOL edzetWKIsKeyEvent(NSEvent *ev) {
    if (ev == nil) return NO;
    NSEventType type = ev.type;
    return type == NSEventTypeKeyDown ||
           type == NSEventTypeKeyUp;
}

- (void)noteUserMouseDownAtEventTimestamp:(NSTimeInterval)timestamp {
    _hasUserMouseDown = YES;
    _lastUserMouseDownTime = CACurrentMediaTime();
    _lastUserMouseDownEventTimestamp = timestamp;
}

- (void)clearUserPointerActivation {
    _hasUserMouseDown = NO;
}

- (BOOL)containsResponder:(NSResponder *)responder {
    if (![responder isKindOfClass:[NSView class]]) return NO;
    NSView *view = (NSView *)responder;
    return view == self || [view isDescendantOf:self];
}

- (BOOL)containsWindowPoint:(NSPoint)pointInWindow {
    NSPoint inSelf = [self convertPoint:pointInWindow fromView:nil];
    if (!NSPointInRect(inSelf, self.bounds)) return NO;
    CAShapeLayer *mask = (CAShapeLayer *)self.layer.mask;
    return !mask || CGPathContainsPoint(mask.path, NULL, inSelf, true);
}

- (BOOL)allowsFocusTransferForEvent:(NSEvent *)ev {
    if (self.hidden) return NO;
    NSWindow *win = self.window;
    if (win != nil && [self containsResponder:win.firstResponder]) {
        return YES;
    }
    if (win != nil && ev != nil && ev.window == win && edzetWKIsMouseDownEvent(ev)) {
        if ([self containsWindowPoint:ev.locationInWindow]) {
            [self noteUserMouseDownAtEventTimestamp:ev.timestamp];
            return YES;
        }
        [self clearUserPointerActivation];
        return NO;
    }
    if (!_hasUserMouseDown) return NO;
    CFTimeInterval age = CACurrentMediaTime() - _lastUserMouseDownTime;
    if (age < 0 || age > 0.35) return NO;
    // Allow benign pointer follow-up events (MouseMoved, LeftMouseDragged, LeftMouseUp,
    // FlagsChanged, etc.) during the 350ms grace window; only reject newer user interaction
    // outside the host (mouse-down elsewhere, or key events while focus is outside the host).
    if (ev != nil && ev.timestamp > _lastUserMouseDownEventTimestamp) {
        if (edzetWKIsMouseDownEvent(ev)) {
            [self clearUserPointerActivation];
            return NO;
        }
        if (edzetWKIsKeyEvent(ev) && (win == nil || ![self containsResponder:win.firstResponder])) {
            return NO;
        }
    }
    return YES;
}

- (BOOL)allowsFocusTransfer {
    return [self allowsFocusTransferForEvent:[NSApp currentEvent]];
}

- (void)applyFrame:(NSRect)frame child:(NSView *)child visible:(BOOL)visible chrome:(const double *)chrome {
    if (!visible) {
        _hasUserMouseDown = NO;
        if (!self.hidden) self.hidden = YES;
        return;
    }
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    if (self.hidden && self.superview != nil && self.superview.subviews.lastObject != self) {
        [self.superview sortSubviewsUsingFunction:edzetWKFrontmost context:(__bridge void *)self];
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
        if (ev != nil && ev.window == self.window && edzetWKIsMouseDownEvent(ev) &&
            ![self containsWindowPoint:ev.locationInWindow]) {
            [self clearUserPointerActivation];
        }
        return nil;
    }
    NSView *hit = [super hitTest:point];
    NSEvent *ev = [NSApp currentEvent];
    if (hit != nil) {
        if (ev != nil && ev.window == self.window && edzetWKIsMouseDownEvent(ev)) {
            [self noteUserMouseDownAtEventTimestamp:ev.timestamp];
        }
    } else if (ev != nil && ev.window == self.window && edzetWKIsMouseDownEvent(ev) &&
               ![self containsWindowPoint:ev.locationInWindow]) {
        [self clearUserPointerActivation];
    }
    return hit;
}

- (void)updateChrome:(const double *)chrome {
    if (chrome == NULL) return;
    CGFloat scale = self.window.backingScaleFactor ?: 1.0;
    if (NSEqualRects(_maskBounds, self.bounds) && _maskScale == scale &&
        memcmp(_chrome, chrome, sizeof(_chrome)) == 0) {
        return;
    }
    _maskBounds = self.bounds;
    _maskScale = scale;
    if (chrome != _chrome) memcpy(_chrome, chrome, sizeof(_chrome));

    CGMutablePathRef path = CGPathCreateMutable();
    CGPathAddRect(path, NULL, self.bounds);
    BOOL clipped = NO;
    for (int i = 0; i < EDZET_WK_CHROME_VALUES; i += 5) {
        if (chrome[i + 2] <= 0 || chrome[i + 3] <= 0) continue;
        CGRect rect = CGRectMake(chrome[i],
                                 NSHeight(self.bounds) - chrome[i + 1] - chrome[i + 3],
                                 chrome[i + 2],
                                 chrome[i + 3]);
        if (!CGRectIntersectsRect(rect, self.bounds)) continue;
        CGFloat radius = chrome[i + 4];
        if (radius < 0) radius = 0;
        CGFloat maxR = MIN(rect.size.width, rect.size.height) * 0.5;
        if (radius > maxR) radius = maxR;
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

// ---------------------------------------------------------------------------
// Weak WKScriptMessageHandler proxy (prevents WKUserContentController cycles)
// ---------------------------------------------------------------------------

@interface EdzetWKScriptMessageProxy : NSObject <WKScriptMessageHandler>
@property(nonatomic, weak) id<WKScriptMessageHandler> target;
- (instancetype)initWithTarget:(id<WKScriptMessageHandler>)target;
@end

@implementation EdzetWKScriptMessageProxy
- (instancetype)initWithTarget:(id<WKScriptMessageHandler>)target {
    self = [super init];
    if (self) {
        _target = target;
    }
    return self;
}
- (void)userContentController:(WKUserContentController *)userContentController
      didReceiveScriptMessage:(WKScriptMessage *)message {
    id<WKScriptMessageHandler> strong = self.target;
    if (strong != nil) {
        [strong userContentController:userContentController didReceiveScriptMessage:message];
    }
}
@end

// ---------------------------------------------------------------------------
// WKWebView subclass adding "Add note here" context menu action
// ---------------------------------------------------------------------------

@interface EdzetWKWebView : WKWebView
@property(nonatomic, copy) NSString *edzetTabID;
@property(nonatomic, copy) NSString *edzetInstanceToken;
@property(nonatomic, assign) NSPoint edzetLastContextPoint;
@end

@implementation EdzetWKWebView

// Guard AppKit firstResponder acquisition so programmatic WebKit operations
// (automation.js el.focus(), page autofocus, navigation, findString:) never
// steal NSWindow firstResponder from Edzet's Wails UI (e.g. while typing in Chat).
// Real user clicks inside the non-cutout viewport authorize focus via hitTest:.
- (BOOL)acceptsFirstResponder {
    if (self.window != nil && [self.superview isKindOfClass:[EdzetWKPageHost class]]) {
        EdzetWKPageHost *host = (EdzetWKPageHost *)self.superview;
        if (![host allowsFocusTransfer]) {
            return NO;
        }
    }
    return [super acceptsFirstResponder];
}

- (BOOL)becomeFirstResponder {
    if (self.window != nil && [self.superview isKindOfClass:[EdzetWKPageHost class]]) {
        EdzetWKPageHost *host = (EdzetWKPageHost *)self.superview;
        if (![host allowsFocusTransfer]) {
            return NO;
        }
    }
    return [super becomeFirstResponder];
}

- (void)willOpenMenu:(NSMenu *)menu withEvent:(NSEvent *)event {
    [super willOpenMenu:menu withEvent:event];
    if (menu == nil) return;

    NSPoint local = [self convertPoint:event.locationInWindow fromView:nil];
    double cssY = self.isFlipped ? local.y : (NSHeight(self.bounds) - local.y);
    self.edzetLastContextPoint = NSMakePoint(local.x, cssY);

    if (menu.numberOfItems > 0) {
        [menu addItem:[NSMenuItem separatorItem]];
    }
    NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:@"Add note here"
                                                  action:@selector(edzetWKAddNoteFromContextMenu:)
                                           keyEquivalent:@""];
    item.target = self;
    [menu addItem:item];
}

- (void)edzetWKAddNoteFromContextMenu:(id)sender {
    (void)sender;
    if (self.edzetTabID.length == 0) return;
    int x = (int)lround(self.edzetLastContextPoint.x);
    int y = (int)lround(self.edzetLastContextPoint.y);
    edzetWKGoOnContextMenuAddNote((char *)self.edzetTabID.UTF8String,
                                  (char *)(self.edzetInstanceToken ?: @"").UTF8String,
                                  x, y);
}

@end

// ---------------------------------------------------------------------------
// Tab controller (delegates + KVO + guaranteed single-shot completion guards)
// ---------------------------------------------------------------------------

static void *kEdzetWKKVOContext = &kEdzetWKKVOContext;

@interface EdzetWKTabController : NSObject <WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate, WKScriptMessageHandler>
@property(nonatomic, copy) NSString *tabID;
@property(nonatomic, copy) NSString *instanceToken;
@property(nonatomic, strong) EdzetWKPageHost *host;
@property(nonatomic, strong) EdzetWKWebView *webView;
@property(nonatomic, assign) BOOL closed;
@property(nonatomic, assign) BOOL kvoRegistered;
@property(nonatomic, assign) double x;
@property(nonatomic, assign) double y;
@property(nonatomic, assign) double width;
@property(nonatomic, assign) double height;
@property(nonatomic, assign) BOOL visible;
@property(nonatomic, assign) BOOL geometryPending;
@property(nonatomic, strong) NSMapTable<WKDownload *, NSString *> *downloadPaths;
@property(nonatomic, copy) void (^pendingAlertHandler)(void);
@property(nonatomic, copy) void (^pendingConfirmHandler)(BOOL);
@property(nonatomic, copy) void (^pendingPromptHandler)(NSString * _Nullable);
- (double *)chromeBuffer;
- (void)cancelPendingDialogsOnMain;
- (void)resolveDialogOnMainWithAccept:(BOOL)accept promptText:(NSString *)promptText;
- (void)syncGeometryOnMain;
- (void)teardownOnMain;
@end

// Global bridge state (all WKWebView/AppKit mutations happen on main queue;
// g_wk_lock protects g_wk_tabs map and scalar bridge flags for cross-thread lookups).
static pthread_mutex_t g_wk_lock = PTHREAD_MUTEX_INITIALIZER;
static _Atomic int g_wk_ready = 0;
static _Atomic int g_wk_shutting_down = 0;

static NSMutableDictionary<NSString *, EdzetWKTabController *> *g_wk_tabs = nil;
static WKWebsiteDataStore *g_wk_data_store = nil; // Main thread only
static WKContentRuleList *g_wk_security_rules = nil; // Main thread only
static WKContentRuleList *g_wk_adblock_rules = nil; // Main thread only
static uint64_t g_wk_security_rules_seq = 0; // Main thread only
static uint64_t g_wk_adblock_rules_seq = 0; // Main thread only
static NSString *g_wk_automation_js = nil; // Main thread only
static NSString *g_wk_overlay_js = nil; // Main thread only
static NSString *g_wk_diagnostics_js = nil; // Main thread only

static NSString *const kEdzetWKAnnotationPreludeJS =
    @"window.__edzetAnnotationEvent = function(payload) {\n"
    @"  try { window.webkit.messageHandlers.edzetAnnotation.postMessage(payload); } catch (_) {}\n"
    @"};\n";

static void edzet_wk_main_sync(dispatch_block_t block) {
    if ([NSThread isMainThread]) {
        block();
    } else if (atomic_load(&g_wk_shutting_down) != 0) {
        dispatch_async(dispatch_get_main_queue(), block);
    } else {
        dispatch_sync(dispatch_get_main_queue(), block);
    }
}

static void edzet_wk_main_async(dispatch_block_t block) {
    if ([NSThread isMainThread]) {
        block();
    } else {
        dispatch_async(dispatch_get_main_queue(), block);
    }
}

static EdzetWKTabController *edzet_wk_lookup_tab(const char *tab_id) {
    if (tab_id == NULL || tab_id[0] == '\0') return nil;
    NSString *key = [NSString stringWithUTF8String:tab_id];
    if (key == nil) return nil;
    pthread_mutex_lock(&g_wk_lock);
    EdzetWKTabController *ctrl = g_wk_tabs[key];
    pthread_mutex_unlock(&g_wk_lock);
    return ctrl;
}

static void edzet_wk_reply_error(int64_t req_id, NSString *msg) {
    const char *utf8 = (msg.length > 0) ? msg.UTF8String : "WebKit operation failed";
    edzetWKGoOnAsyncResult(req_id, 0, NULL, 0, (char *)utf8);
}

static void edzet_wk_reply_bytes(int64_t req_id, const void *bytes, size_t len) {
    edzetWKGoOnAsyncResult(req_id, 1, (void *)bytes, len, NULL);
}

static void edzet_wk_reply_string(int64_t req_id, NSString *str) {
    if (str == nil) {
        edzetWKGoOnAsyncResult(req_id, 1, (void *)"", 0, NULL);
        return;
    }
    NSData *data = [str dataUsingEncoding:NSUTF8StringEncoding];
    edzetWKGoOnAsyncResult(req_id, 1, (void *)data.bytes, data.length, NULL);
}

@implementation EdzetWKTabController {
    double _chrome[EDZET_WK_CHROME_VALUES];
}

- (instancetype)init {
    self = [super init];
    if (self) {
        _downloadPaths = [NSMapTable strongToStrongObjectsMapTable];
    }
    return self;
}

- (double *)chromeBuffer {
    return _chrome;
}

- (void)dealloc {
    // Safety net: ensure any pending WebKit UI completion handler is invoked
    // even if dealloc runs unexpectedly, preventing NSInternalInconsistencyException.
    void (^alertH)(void) = self.pendingAlertHandler;
    self.pendingAlertHandler = nil;
    void (^confirmH)(BOOL) = self.pendingConfirmHandler;
    self.pendingConfirmHandler = nil;
    void (^promptH)(NSString * _Nullable) = self.pendingPromptHandler;
    self.pendingPromptHandler = nil;

    if (alertH || confirmH || promptH) {
        dispatch_block_t cleanup = ^{
            if (alertH) alertH();
            if (confirmH) confirmH(NO);
            if (promptH) promptH(nil);
        };
        if ([NSThread isMainThread]) {
            cleanup();
        } else {
            dispatch_async(dispatch_get_main_queue(), cleanup);
        }
    }
}

- (void)cancelPendingDialogsOnMain {
    void (^alertH)(void) = self.pendingAlertHandler;
    self.pendingAlertHandler = nil;
    void (^confirmH)(BOOL) = self.pendingConfirmHandler;
    self.pendingConfirmHandler = nil;
    void (^promptH)(NSString * _Nullable) = self.pendingPromptHandler;
    self.pendingPromptHandler = nil;

    if (alertH) alertH();
    if (confirmH) confirmH(NO);
    if (promptH) promptH(nil);
}

- (void)resolveDialogOnMainWithAccept:(BOOL)accept promptText:(NSString *)promptText {
    if (self.pendingAlertHandler) {
        void (^h)(void) = self.pendingAlertHandler;
        self.pendingAlertHandler = nil;
        h();
        return;
    }
    if (self.pendingConfirmHandler) {
        void (^h)(BOOL) = self.pendingConfirmHandler;
        self.pendingConfirmHandler = nil;
        h(accept);
        return;
    }
    if (self.pendingPromptHandler) {
        void (^h)(NSString * _Nullable) = self.pendingPromptHandler;
        self.pendingPromptHandler = nil;
        h(accept ? (promptText ?: @"") : nil);
        return;
    }
}

- (void)syncGeometryOnMain {
    if (self.closed) return;
    double x = 0, y = 0, w = 0, h = 0;
    BOOL vis = NO;
    double chrome[EDZET_WK_CHROME_VALUES];

    pthread_mutex_lock(&g_wk_lock);
    self.geometryPending = NO;
    x = self.x;
    y = self.y;
    w = self.width;
    h = self.height;
    vis = self.visible;
    memcpy(chrome, _chrome, sizeof(chrome));
    pthread_mutex_unlock(&g_wk_lock);

    if (self.host != nil && self.webView != nil && self.host.superview != nil) {
        NSRect frame = edzet_wk_compute_frame(self.host.superview, x, y, w, h);
        [self.host applyFrame:frame child:self.webView visible:vis chrome:chrome];
    }
}

- (void)teardownOnMain {
    if (self.closed) return;
    self.closed = YES;

    [self cancelPendingDialogsOnMain];

    EdzetWKWebView *wv = self.webView;
    if (wv != nil) {
        if (self.kvoRegistered) {
            self.kvoRegistered = NO;
            @try { [wv removeObserver:self forKeyPath:@"URL" context:kEdzetWKKVOContext]; } @catch (NSException *e) {}
            @try { [wv removeObserver:self forKeyPath:@"title" context:kEdzetWKKVOContext]; } @catch (NSException *e) {}
            @try { [wv removeObserver:self forKeyPath:@"loading" context:kEdzetWKKVOContext]; } @catch (NSException *e) {}
            @try { [wv removeObserver:self forKeyPath:@"canGoBack" context:kEdzetWKKVOContext]; } @catch (NSException *e) {}
            @try { [wv removeObserver:self forKeyPath:@"canGoForward" context:kEdzetWKKVOContext]; } @catch (NSException *e) {}
        }
        WKUserContentController *ucc = wv.configuration.userContentController;
        if (ucc != nil) {
            [ucc removeScriptMessageHandlerForName:@"edzetAnnotation" contentWorld:WKContentWorld.defaultClientWorld];
            [ucc removeScriptMessageHandlerForName:@"edzetMeta" contentWorld:WKContentWorld.defaultClientWorld];
            [ucc removeScriptMessageHandlerForName:@"edzetDiag" contentWorld:WKContentWorld.pageWorld];
            [ucc removeAllUserScripts];
            [ucc removeAllContentRuleLists];
        }
        wv.navigationDelegate = nil;
        wv.UIDelegate = nil;
        [wv stopLoading];
        [wv removeFromSuperview];
    }
    [self.host removeFromSuperview];
    NSArray<WKDownload *> *activeDownloads = [[self.downloadPaths keyEnumerator] allObjects];
    [self.downloadPaths removeAllObjects];
    for (WKDownload *dl in activeDownloads) {
        [dl cancel:^(NSData *resumeData) {
            (void)resumeData;
        }];
    }
    self.webView = nil;
    self.host = nil;
}

// --- KVO for URL, title, loading, canGoBack, canGoForward ---

- (void)observeValueForKeyPath:(NSString *)keyPath
                      ofObject:(id)object
                        change:(NSDictionary<NSKeyValueChangeKey, id> *)change
                       context:(void *)context {
    if (context != kEdzetWKKVOContext) {
        [super observeValueForKeyPath:keyPath ofObject:object change:change context:context];
        return;
    }
    if (self.closed || object != self.webView) return;

    char *tid = (char *)self.tabID.UTF8String;
    char *tok = (char *)(self.instanceToken ?: @"").UTF8String;

    if ([keyPath isEqualToString:@"URL"]) {
        NSString *urlStr = self.webView.URL.absoluteString ?: @"";
        edzetWKGoOnURLChange(tid, tok, (char *)urlStr.UTF8String);
    } else if ([keyPath isEqualToString:@"title"]) {
        NSString *title = self.webView.title ?: @"";
        edzetWKGoOnTitleChange(tid, tok, (char *)title.UTF8String);
    } else if ([keyPath isEqualToString:@"loading"] ||
               [keyPath isEqualToString:@"canGoBack"] ||
               [keyPath isEqualToString:@"canGoForward"]) {
        edzetWKGoOnLoadingChange(tid, tok,
                                 self.webView.loading ? 1 : 0,
                                 self.webView.canGoBack ? 1 : 0,
                                 self.webView.canGoForward ? 1 : 0);
    }
}

// --- WKScriptMessageHandler ---

- (void)userContentController:(WKUserContentController *)userContentController
      didReceiveScriptMessage:(WKScriptMessage *)message {
    (void)userContentController;
    if (self.closed || message == nil) return;

    NSString *channel = message.name ?: @"";
    NSString *payload = nil;
    if ([message.body isKindOfClass:[NSString class]]) {
        payload = (NSString *)message.body;
    } else if (message.body != nil && [NSJSONSerialization isValidJSONObject:message.body]) {
        NSData *data = [NSJSONSerialization dataWithJSONObject:message.body options:0 error:nil];
        if (data != nil) {
            payload = [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding];
        }
    }
    if (payload == nil) return;

    edzetWKGoOnScriptMessage((char *)self.tabID.UTF8String,
                             (char *)(self.instanceToken ?: @"").UTF8String,
                             (char *)channel.UTF8String,
                             (char *)payload.UTF8String);
}

// --- WKNavigationDelegate ---

- (void)webView:(WKWebView *)webView
    decidePolicyForNavigationAction:(WKNavigationAction *)navigationAction
                    decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
    (void)webView;
    __block BOOL called = NO;
    void (^once)(WKNavigationActionPolicy) = ^(WKNavigationActionPolicy policy) {
        if (called) return;
        called = YES;
        decisionHandler(policy);
    };

    @try {
        if (self.closed) {
            once(WKNavigationActionPolicyCancel);
            return;
        }
        NSString *urlStr = navigationAction.request.URL.absoluteString ?: @"";
        BOOL targetFrameNil = (navigationAction.targetFrame == nil);
        BOOL isMainFrame = targetFrameNil || navigationAction.targetFrame.isMainFrame;
        BOOL isUserGesture = (navigationAction.navigationType == WKNavigationTypeLinkActivated ||
                              navigationAction.navigationType == WKNavigationTypeFormSubmitted);

        int decision = edzetWKGoOnBeforeNavigate((char *)self.tabID.UTF8String,
                                                 (char *)(self.instanceToken ?: @"").UTF8String,
                                                 (char *)urlStr.UTF8String,
                                                 isMainFrame ? 1 : 0,
                                                 isUserGesture ? 1 : 0,
                                                 targetFrameNil ? 1 : 0);
        if (decision != 0) {
            once(WKNavigationActionPolicyCancel);
        } else {
            once(WKNavigationActionPolicyAllow);
        }
    } @catch (NSException *e) {
        once(WKNavigationActionPolicyCancel);
    }
}

- (void)webView:(WKWebView *)webView
    decidePolicyForNavigationResponse:(WKNavigationResponse *)navigationResponse
                      decisionHandler:(void (^)(WKNavigationResponsePolicy))decisionHandler {
    (void)webView;
    __block BOOL called = NO;
    void (^once)(WKNavigationResponsePolicy) = ^(WKNavigationResponsePolicy policy) {
        if (called) return;
        called = YES;
        decisionHandler(policy);
    };

    @try {
        if (self.closed) {
            once(WKNavigationResponsePolicyCancel);
            return;
        }
        BOOL forceDownload = !navigationResponse.canShowMIMEType;
        if (!forceDownload && [navigationResponse.response isKindOfClass:[NSHTTPURLResponse class]]) {
            NSHTTPURLResponse *httpResp = (NSHTTPURLResponse *)navigationResponse.response;
            for (NSString *k in httpResp.allHeaderFields) {
                if ([k isKindOfClass:[NSString class]] && [k caseInsensitiveCompare:@"Content-Disposition"] == NSOrderedSame) {
                    NSString *val = [NSString stringWithFormat:@"%@", httpResp.allHeaderFields[k]];
                    NSRange semi = [val rangeOfString:@";"];
                    NSString *dispType = (semi.location == NSNotFound) ? val : [val substringToIndex:semi.location];
                    dispType = [dispType stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
                    if ([dispType caseInsensitiveCompare:@"attachment"] == NSOrderedSame) {
                        forceDownload = YES;
                    }
                    break;
                }
            }
        }
        if (forceDownload) {
            once(WKNavigationResponsePolicyDownload);
        } else {
            once(WKNavigationResponsePolicyAllow);
        }
    } @catch (NSException *e) {
        once(WKNavigationResponsePolicyCancel);
    }
}

- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation {
    (void)navigation;
    if (self.closed) return;
    NSString *urlStr = webView.URL.absoluteString ?: @"";
    edzetWKGoOnURLChange((char *)self.tabID.UTF8String,
                         (char *)(self.instanceToken ?: @"").UTF8String,
                         (char *)urlStr.UTF8String);
    edzetWKGoOnLoadingChange((char *)self.tabID.UTF8String,
                             (char *)(self.instanceToken ?: @"").UTF8String,
                             webView.loading ? 1 : 0,
                             webView.canGoBack ? 1 : 0,
                             webView.canGoForward ? 1 : 0);
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    (void)navigation;
    if (self.closed) return;
    NSString *urlStr = webView.URL.absoluteString ?: @"";
    NSString *title = webView.title ?: @"";
    if (urlStr.length > 0) {
        edzetWKGoOnURLChange((char *)self.tabID.UTF8String,
                             (char *)(self.instanceToken ?: @"").UTF8String,
                             (char *)urlStr.UTF8String);
    }
    if (title.length > 0) {
        edzetWKGoOnTitleChange((char *)self.tabID.UTF8String,
                               (char *)(self.instanceToken ?: @"").UTF8String,
                               (char *)title.UTF8String);
    }
    edzetWKGoOnLoadingChange((char *)self.tabID.UTF8String,
                             (char *)(self.instanceToken ?: @"").UTF8String,
                             0,
                             webView.canGoBack ? 1 : 0,
                             webView.canGoForward ? 1 : 0);
}

- (void)reportNavigationError:(NSError *)error webView:(WKWebView *)webView {
    if (self.closed || error == nil) return;
    // Ignore benign cancellations and policy/download handoffs.
    if ([error.domain isEqualToString:NSURLErrorDomain] && error.code == NSURLErrorCancelled) {
        return;
    }
    if ([error.domain isEqualToString:@"WebKitErrorDomain"] && error.code == 102) {
        return;
    }
    NSURL *failingNSURL = error.userInfo[NSURLErrorFailingURLErrorKey];
    NSString *failedURL = failingNSURL.absoluteString ?: webView.URL.absoluteString ?: @"";
    NSString *errText = error.localizedDescription ?: @"Navigation failed";
    edzetWKGoOnLoadError((char *)self.tabID.UTF8String,
                         (char *)(self.instanceToken ?: @"").UTF8String,
                         (int)error.code,
                         (char *)errText.UTF8String,
                         (char *)failedURL.UTF8String);
}

- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)navigation;
    [self reportNavigationError:error webView:webView];
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)navigation;
    [self reportNavigationError:error webView:webView];
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView *)webView {
    (void)webView;
    if (self.closed) return;
    edzetWKGoOnProcessTerminated((char *)self.tabID.UTF8String,
                                 (char *)(self.instanceToken ?: @"").UTF8String);
}

- (void)webView:(WKWebView *)webView
    navigationResponse:(WKNavigationResponse *)navigationResponse
     didBecomeDownload:(WKDownload *)download {
    (void)webView;
    (void)navigationResponse;
    if (self.closed) {
        [download cancel:^(NSData *resumeData) { (void)resumeData; }];
        return;
    }
    download.delegate = self;
}

- (void)webView:(WKWebView *)webView
    navigationAction:(WKNavigationAction *)navigationAction
   didBecomeDownload:(WKDownload *)download {
    (void)webView;
    (void)navigationAction;
    if (self.closed) {
        [download cancel:^(NSData *resumeData) { (void)resumeData; }];
        return;
    }
    download.delegate = self;
}

// --- WKDownloadDelegate ---

- (void)download:(WKDownload *)download
    decideDestinationUsingResponse:(NSURLResponse *)response
                 suggestedFilename:(NSString *)suggestedFilename
                 completionHandler:(void (^)(NSURL * _Nullable))completionHandler {
    __block BOOL called = NO;
    void (^once)(NSURL * _Nullable) = ^(NSURL * _Nullable destURL) {
        if (called) return;
        called = YES;
        completionHandler(destURL);
    };

    @try {
        if (self.closed) {
            once(nil);
            return;
        }
        NSString *urlStr = response.URL.absoluteString ?: @"";
        NSString *suggested = suggestedFilename ?: @"";
        char destBuf[2048];
        destBuf[0] = '\0';

        int allow = edzetWKGoOnBeforeDownload((char *)self.tabID.UTF8String,
                                              (char *)(self.instanceToken ?: @"").UTF8String,
                                              (char *)urlStr.UTF8String,
                                              (char *)suggested.UTF8String,
                                              destBuf,
                                              sizeof(destBuf));
        if (allow == 0 || destBuf[0] == '\0') {
            once(nil);
            return;
        }
        NSString *destPath = [NSString stringWithUTF8String:destBuf];
        if (destPath.length == 0) {
            once(nil);
            return;
        }
        [self.downloadPaths setObject:destPath forKey:download];
        once([NSURL fileURLWithPath:destPath]);
    } @catch (NSException *e) {
        once(nil);
    }
}

- (void)downloadDidFinish:(WKDownload *)download {
    NSString *destPath = [self.downloadPaths objectForKey:download];
    [self.downloadPaths removeObjectForKey:download];
    if (destPath.length == 0) return;
    int64_t bytes = 0;
    NSDictionary *attrs = [[NSFileManager defaultManager] attributesOfItemAtPath:destPath error:nil];
    if (attrs != nil) {
        bytes = [attrs[NSFileSize] longLongValue];
    }
    edzetWKGoOnDownloadUpdated((char *)self.tabID.UTF8String,
                               (char *)(self.instanceToken ?: @"").UTF8String,
                               (char *)destPath.UTF8String,
                               (char *)"complete",
                               bytes);
}

- (void)download:(WKDownload *)download
    didFailWithError:(NSError *)error
          resumeData:(NSData *)resumeData {
    (void)error;
    (void)resumeData;
    NSString *destPath = [self.downloadPaths objectForKey:download];
    [self.downloadPaths removeObjectForKey:download];
    if (destPath.length == 0) return;
    edzetWKGoOnDownloadUpdated((char *)self.tabID.UTF8String,
                               (char *)(self.instanceToken ?: @"").UTF8String,
                               (char *)destPath.UTF8String,
                               (char *)"interrupted",
                               0);
}

// --- WKUIDelegate (popups + guaranteed single-shot JS dialogs) ---

- (nullable WKWebView *)webView:(WKWebView *)webView
 createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
            forNavigationAction:(WKNavigationAction *)navigationAction
                 windowFeatures:(WKWindowFeatures *)windowFeatures {
    (void)webView;
    (void)configuration;
    (void)windowFeatures;
    if (self.closed) return nil;
    NSString *urlStr = navigationAction.request.URL.absoluteString ?: @"";
    BOOL isUserGesture = (navigationAction.navigationType == WKNavigationTypeLinkActivated ||
                          navigationAction.navigationType == WKNavigationTypeFormSubmitted);
    if (urlStr.length > 0) {
        edzetWKGoOnPopup((char *)self.tabID.UTF8String,
                         (char *)(self.instanceToken ?: @"").UTF8String,
                         (char *)urlStr.UTF8String,
                         isUserGesture ? 1 : 0);
    }
    return nil;
}

- (void)webView:(WKWebView *)webView
    runJavaScriptAlertPanelWithMessage:(NSString *)message
                      initiatedByFrame:(WKFrameInfo *)frame
                     completionHandler:(void (^)(void))completionHandler {
    (void)webView;
    __block BOOL called = NO;
    void (^once)(void) = ^{
        if (called) return;
        called = YES;
        completionHandler();
    };
    if (self.closed) {
        once();
        return;
    }
    [self cancelPendingDialogsOnMain];
    self.pendingAlertHandler = once;

    NSString *origin = frame.request.URL.absoluteString ?: @"";
    edzetWKGoOnJSDialog((char *)self.tabID.UTF8String,
                        (char *)(self.instanceToken ?: @"").UTF8String,
                        (char *)origin.UTF8String,
                        (char *)"alert",
                        (char *)(message ?: @"").UTF8String,
                        (char *)"");
}

- (void)webView:(WKWebView *)webView
    runJavaScriptConfirmPanelWithMessage:(NSString *)message
                        initiatedByFrame:(WKFrameInfo *)frame
                       completionHandler:(void (^)(BOOL))completionHandler {
    (void)webView;
    __block BOOL called = NO;
    void (^once)(BOOL) = ^(BOOL ok) {
        if (called) return;
        called = YES;
        completionHandler(ok);
    };
    if (self.closed) {
        once(NO);
        return;
    }
    [self cancelPendingDialogsOnMain];
    self.pendingConfirmHandler = once;

    NSString *origin = frame.request.URL.absoluteString ?: @"";
    edzetWKGoOnJSDialog((char *)self.tabID.UTF8String,
                        (char *)(self.instanceToken ?: @"").UTF8String,
                        (char *)origin.UTF8String,
                        (char *)"confirm",
                        (char *)(message ?: @"").UTF8String,
                        (char *)"");
}

- (void)webView:(WKWebView *)webView
    runJavaScriptTextInputPanelWithPrompt:(NSString *)prompt
                              defaultText:(nullable NSString *)defaultText
                         initiatedByFrame:(WKFrameInfo *)frame
                        completionHandler:(void (^)(NSString * _Nullable))completionHandler {
    (void)webView;
    __block BOOL called = NO;
    void (^once)(NSString * _Nullable) = ^(NSString * _Nullable result) {
        if (called) return;
        called = YES;
        completionHandler(result);
    };
    if (self.closed) {
        once(nil);
        return;
    }
    [self cancelPendingDialogsOnMain];
    self.pendingPromptHandler = once;

    NSString *origin = frame.request.URL.absoluteString ?: @"";
    edzetWKGoOnJSDialog((char *)self.tabID.UTF8String,
                        (char *)(self.instanceToken ?: @"").UTF8String,
                        (char *)origin.UTF8String,
                        (char *)"prompt",
                        (char *)(prompt ?: @"").UTF8String,
                        (char *)(defaultText ?: @"").UTF8String);
}

@end

static void edzet_wk_clear_other_page_hosts(NSView *root, EdzetWKPageHost *keepHost) {
    if (root == nil) return;
    if ([root isKindOfClass:[EdzetWKPageHost class]]) {
        EdzetWKPageHost *host = (EdzetWKPageHost *)root;
        if (host != keepHost) {
            [host clearUserPointerActivation];
        }
        return;
    }
    for (NSView *sub in root.subviews) {
        edzet_wk_clear_other_page_hosts(sub, keepHost);
    }
}

static BOOL edzet_wk_nswindow_makeFirstResponder(id self, SEL _cmd, NSResponder *aResponder) {
    (void)_cmd;
    EdzetWKPageHost *targetHost = nil;
    if ([aResponder isKindOfClass:[NSView class]]) {
        NSView *v = (NSView *)aResponder;
        while (v != nil) {
            if ([v isKindOfClass:[EdzetWKPageHost class]]) {
                targetHost = (EdzetWKPageHost *)v;
                if (![targetHost allowsFocusTransfer]) {
                    return NO;
                }
                break;
            }
            v = v.superview;
        }
    }
    SEL origSel = @selector(edzet_wk_swizzled_makeFirstResponder:);
    IMP imp = [self methodForSelector:origSel];
    if (imp != NULL) {
        BOOL (*orig)(id, SEL, NSResponder *) = (BOOL (*)(id, SEL, NSResponder *))imp;
        BOOL ok = orig(self, origSel, aResponder);
        if (ok && [self isKindOfClass:[NSWindow class]]) {
            edzet_wk_clear_other_page_hosts(((NSWindow *)self).contentView, targetHost);
        }
        return ok;
    }
    return NO;
}

static void edzet_wk_install_focus_guard(void) {
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        Class winClass = [NSWindow class];
        if (winClass == Nil) return;
        SEL origSel = @selector(makeFirstResponder:);
        SEL swizzledSel = @selector(edzet_wk_swizzled_makeFirstResponder:);
        Method origMethod = class_getInstanceMethod(winClass, origSel);
        if (origMethod != NULL) {
            if (class_addMethod(winClass, swizzledSel, (IMP)edzet_wk_nswindow_makeFirstResponder, method_getTypeEncoding(origMethod))) {
                Method swizzledMethod = class_getInstanceMethod(winClass, swizzledSel);
                if (swizzledMethod != NULL) {
                    method_exchangeImplementations(origMethod, swizzledMethod);
                }
            }
        }
    });
}

// ---------------------------------------------------------------------------
// Public C bridge API
// ---------------------------------------------------------------------------

int edzet_wk_bridge_init(const char *store_uuid,
                         const char *automation_js,
                         const char *overlay_js,
                         const char *diagnostics_js,
                         char *err_buf,
                         size_t err_buf_len) {
    if (err_buf && err_buf_len > 0) err_buf[0] = '\0';

    NSString *uuidStr = (store_uuid != NULL && store_uuid[0] != '\0')
        ? [NSString stringWithUTF8String:store_uuid]
        : nil;
    NSString *autoJS = automation_js ? [NSString stringWithUTF8String:automation_js] : @"";
    NSString *overJS = overlay_js ? [NSString stringWithUTF8String:overlay_js] : @"";
    NSString *diagJS = diagnostics_js ? [NSString stringWithUTF8String:diagnostics_js] : @"";

    atomic_store(&g_wk_shutting_down, 0);

    __block int ok = 0;
    __block NSString *initErr = nil;

    edzet_wk_main_sync(^{
        edzet_wk_install_focus_guard();
        @try {
            pthread_mutex_lock(&g_wk_lock);
            if (g_wk_tabs == nil) {
                g_wk_tabs = [[NSMutableDictionary alloc] init];
            }
            pthread_mutex_unlock(&g_wk_lock);

            // Strict WKWebsiteDataStore isolation: NEVER touch defaultDataStore!
            if (uuidStr.length > 0) {
                NSUUID *uuid = [[NSUUID alloc] initWithUUIDString:uuidStr];
                if (uuid != nil) {
                    if (@available(macOS 14.0, *)) {
                        g_wk_data_store = [WKWebsiteDataStore dataStoreForIdentifier:uuid];
                    } else {
                        g_wk_data_store = [WKWebsiteDataStore nonPersistentDataStore];
                    }
                } else {
                    g_wk_data_store = [WKWebsiteDataStore nonPersistentDataStore];
                }
            } else {
                g_wk_data_store = [WKWebsiteDataStore nonPersistentDataStore];
            }

            if (g_wk_data_store == nil) {
                initErr = @"failed to initialize isolated WKWebsiteDataStore";
                return;
            }

            g_wk_automation_js = [autoJS copy];
            g_wk_overlay_js = [overJS copy];
            g_wk_diagnostics_js = [diagJS copy];
            atomic_store(&g_wk_ready, 1);
            ok = 1;
        } @catch (NSException *e) {
            initErr = e.reason ?: @"WebKit initialization exception";
        }
    });

    if (!ok) {
        if (err_buf && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "%s", (initErr ?: @"WebKit init failed").UTF8String);
        }
        return -1;
    }
    return 0;
}

void edzet_wk_bridge_shutdown(void) {
    if (atomic_exchange(&g_wk_ready, 0) == 0) {
        return;
    }
    atomic_store(&g_wk_shutting_down, 1);

    dispatch_block_t cleanup = ^{
        NSArray<EdzetWKTabController *> *allTabs = nil;
        pthread_mutex_lock(&g_wk_lock);
        if (g_wk_tabs != nil) {
            allTabs = [g_wk_tabs allValues];
            [g_wk_tabs removeAllObjects];
        }
        pthread_mutex_unlock(&g_wk_lock);

        for (EdzetWKTabController *ctrl in allTabs) {
            [ctrl teardownOnMain];
        }
        g_wk_security_rules = nil;
        g_wk_adblock_rules = nil;
        g_wk_data_store = nil;
        g_wk_automation_js = nil;
        g_wk_overlay_js = nil;
        g_wk_diagnostics_js = nil;
    };

    if ([NSThread isMainThread]) {
        cleanup();
    } else {
        dispatch_sync(dispatch_get_main_queue(), cleanup);
    }
    atomic_store(&g_wk_shutting_down, 0);
}

static NSAppearance *edzet_wk_ns_appearance(NSString *appearance) {
    if ([appearance isEqualToString:@"light"]) {
        return [NSAppearance appearanceNamed:NSAppearanceNameAqua];
    }
    if ([appearance isEqualToString:@"dark"]) {
        return [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    }
    return nil;
}

int edzet_wk_open_tab(const edzet_wk_tab_params_t *params,
                      char *err_buf,
                      size_t err_buf_len) {
    if (err_buf && err_buf_len > 0) err_buf[0] = '\0';
    if (params == NULL || params->tab_id == NULL || params->tab_id[0] == '\0') {
        if (err_buf && err_buf_len > 0) snprintf(err_buf, err_buf_len, "tab_id is empty");
        return -1;
    }
    if (atomic_load(&g_wk_ready) == 0) {
        if (err_buf && err_buf_len > 0) snprintf(err_buf, err_buf_len, "WebKit bridge is not initialized");
        return -1;
    }

    NSString *tabID = [NSString stringWithUTF8String:params->tab_id];
    NSString *token = params->instance_token ? [NSString stringWithUTF8String:params->instance_token] : @"";
    NSString *urlStr = (params->url && params->url[0] != '\0') ? [NSString stringWithUTF8String:params->url] : @"about:blank";
    NSString *appearance = params->appearance ? [NSString stringWithUTF8String:params->appearance] : @"system";
    NSString *customUA = (params->custom_user_agent && params->custom_user_agent[0] != '\0')
        ? [NSString stringWithUTF8String:params->custom_user_agent]
        : nil;
    double zoom = params->zoom > 0 ? params->zoom : 1.0;
    uintptr_t parentHandle = params->parent_window_handle;
    double x = params->x;
    double y = params->y;
    double w = params->width > 0 ? params->width : 800;
    double h = params->height > 0 ? params->height : 600;
    BOOL visible = params->visible != 0;
    NSData *chromeData = [NSData dataWithBytes:params->chrome length:sizeof(params->chrome)];

    __block int ok = 0;
    __block NSString *openErr = nil;

    edzet_wk_main_sync(^{
        @try {
            if (atomic_load(&g_wk_ready) == 0 || g_wk_data_store == nil) {
                openErr = @"WebKit bridge is not ready";
                return;
            }
            NSView *parentView = nil;
            if (parentHandle != 0) {
                id obj = (__bridge id)(void *)parentHandle;
                if ([obj isKindOfClass:[NSWindow class]]) {
                    parentView = [(NSWindow *)obj contentView];
                } else if ([obj isKindOfClass:[NSView class]]) {
                    parentView = (NSView *)obj;
                }
            }
            if (parentView == nil) {
                openErr = @"parent NSWindow/NSView handle is not available";
                return;
            }

            // Tear down any stale controller with the same tabID cleanly.
            EdzetWKTabController *prev = nil;
            pthread_mutex_lock(&g_wk_lock);
            prev = g_wk_tabs[tabID];
            if (prev != nil) {
                [g_wk_tabs removeObjectForKey:tabID];
            }
            pthread_mutex_unlock(&g_wk_lock);
            if (prev != nil) {
                [prev teardownOnMain];
            }

            EdzetWKTabController *ctrl = [[EdzetWKTabController alloc] init];
            ctrl.tabID = tabID;
            ctrl.instanceToken = token;
            ctrl.x = x;
            ctrl.y = y;
            ctrl.width = w;
            ctrl.height = h;
            ctrl.visible = visible;
            memcpy([ctrl chromeBuffer], chromeData.bytes, chromeData.length);

            WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
            cfg.websiteDataStore = g_wk_data_store;
            cfg.defaultWebpagePreferences.allowsContentJavaScript = YES;
            cfg.preferences.javaScriptCanOpenWindowsAutomatically = NO;
            cfg.mediaTypesRequiringUserActionForPlayback = WKAudiovisualMediaTypeNone;

            WKUserContentController *ucc = [[WKUserContentController alloc] init];
            EdzetWKScriptMessageProxy *proxy = [[EdzetWKScriptMessageProxy alloc] initWithTarget:ctrl];

            // Isolated defaultClientWorld handlers (page JS cannot spoof these).
            [ucc addScriptMessageHandler:proxy contentWorld:WKContentWorld.defaultClientWorld name:@"edzetAnnotation"];
            [ucc addScriptMessageHandler:proxy contentWorld:WKContentWorld.defaultClientWorld name:@"edzetMeta"];
            // Page-world diagnostics handler (payload strictly sanitized by Go).
            [ucc addScriptMessageHandler:proxy contentWorld:WKContentWorld.pageWorld name:@"edzetDiag"];

            // Inject defaultClientWorld scripts: annotation prelude, automation.js, overlay.js.
            WKUserScript *preludeScript = [[WKUserScript alloc] initWithSource:kEdzetWKAnnotationPreludeJS
                                                                 injectionTime:WKUserScriptInjectionTimeAtDocumentStart
                                                              forMainFrameOnly:YES
                                                                inContentWorld:WKContentWorld.defaultClientWorld];
            [ucc addUserScript:preludeScript];

            if (g_wk_automation_js.length > 0) {
                WKUserScript *autoScript = [[WKUserScript alloc] initWithSource:g_wk_automation_js
                                                                  injectionTime:WKUserScriptInjectionTimeAtDocumentStart
                                                               forMainFrameOnly:YES
                                                                 inContentWorld:WKContentWorld.defaultClientWorld];
                [ucc addUserScript:autoScript];
            }
            if (g_wk_overlay_js.length > 0) {
                WKUserScript *overlayScript = [[WKUserScript alloc] initWithSource:g_wk_overlay_js
                                                                     injectionTime:WKUserScriptInjectionTimeAtDocumentEnd
                                                                  forMainFrameOnly:YES
                                                                    inContentWorld:WKContentWorld.defaultClientWorld];
                [ucc addUserScript:overlayScript];
            }
            // Inject page-world diagnostics observer.
            if (g_wk_diagnostics_js.length > 0) {
                WKUserScript *diagScript = [[WKUserScript alloc] initWithSource:g_wk_diagnostics_js
                                                                  injectionTime:WKUserScriptInjectionTimeAtDocumentStart
                                                               forMainFrameOnly:YES
                                                                 inContentWorld:WKContentWorld.pageWorld];
                [ucc addUserScript:diagScript];
            }

            // Attach always-on security rule list and active adblock rule list.
            if (g_wk_security_rules != nil) {
                [ucc addContentRuleList:g_wk_security_rules];
            }
            if (g_wk_adblock_rules != nil) {
                [ucc addContentRuleList:g_wk_adblock_rules];
            }
            cfg.userContentController = ucc;

            NSRect frame = edzet_wk_compute_frame(parentView, x, y, w, h);
            EdzetWKPageHost *host = [[EdzetWKPageHost alloc] initWithFrame:frame];
            host.wantsLayer = YES;
            host.autoresizingMask = parentView.isFlipped ? NSViewMaxYMargin : NSViewMinYMargin;
            host.hidden = YES;
            [parentView addSubview:host];

            EdzetWKWebView *wv = [[EdzetWKWebView alloc] initWithFrame:host.bounds configuration:cfg];
            wv.edzetTabID = tabID;
            wv.edzetInstanceToken = token;
            wv.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
            wv.navigationDelegate = ctrl;
            wv.UIDelegate = ctrl;
            wv.pageZoom = zoom;
            wv.appearance = edzet_wk_ns_appearance(appearance);
            // CRITICAL: leave customUserAgent = nil by default so Apple WebKit's
            // native Site-Specific Quirks remain active (verified on TikTok!).
            if (customUA.length > 0) {
                wv.customUserAgent = customUA;
            }
            [host addSubview:wv];

            ctrl.host = host;
            ctrl.webView = wv;

            [wv addObserver:ctrl forKeyPath:@"URL" options:NSKeyValueObservingOptionNew context:kEdzetWKKVOContext];
            [wv addObserver:ctrl forKeyPath:@"title" options:NSKeyValueObservingOptionNew context:kEdzetWKKVOContext];
            [wv addObserver:ctrl forKeyPath:@"loading" options:NSKeyValueObservingOptionNew context:kEdzetWKKVOContext];
            [wv addObserver:ctrl forKeyPath:@"canGoBack" options:NSKeyValueObservingOptionNew context:kEdzetWKKVOContext];
            [wv addObserver:ctrl forKeyPath:@"canGoForward" options:NSKeyValueObservingOptionNew context:kEdzetWKKVOContext];
            ctrl.kvoRegistered = YES;

            pthread_mutex_lock(&g_wk_lock);
            g_wk_tabs[tabID] = ctrl;
            pthread_mutex_unlock(&g_wk_lock);

            if (visible) {
                [host applyFrame:frame child:wv visible:YES chrome:(const double *)chromeData.bytes];
            }

            NSURL *nsURL = [NSURL URLWithString:urlStr];
            if (nsURL != nil) {
                [wv loadRequest:[NSURLRequest requestWithURL:nsURL]];
            }
            ok = 1;
        } @catch (NSException *e) {
            openErr = e.reason ?: @"failed to open WKWebView tab";
        }
    });

    if (!ok) {
        if (err_buf && err_buf_len > 0) {
            snprintf(err_buf, err_buf_len, "%s", (openErr ?: @"failed to open WKWebView tab").UTF8String);
        }
        return -1;
    }
    return 0;
}

int edzet_wk_close_tab(const char *tab_id) {
    if (tab_id == NULL || tab_id[0] == '\0') return 0;
    NSString *key = [NSString stringWithUTF8String:tab_id];
    if (key == nil) return 0;

    EdzetWKTabController *ctrl = nil;
    pthread_mutex_lock(&g_wk_lock);
    ctrl = g_wk_tabs[key];
    if (ctrl != nil) {
        [g_wk_tabs removeObjectForKey:key];
    }
    pthread_mutex_unlock(&g_wk_lock);

    if (ctrl != nil) {
        edzet_wk_main_sync(^{
            [ctrl teardownOnMain];
        });
    }
    return 0;
}

int edzet_wk_navigate(const char *tab_id, const char *url) {
    if (tab_id == NULL || url == NULL) return -1;
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return -1;
    NSString *urlStr = [NSString stringWithUTF8String:url];
    if (urlStr == nil) return -1;

    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) return;
        NSURL *nsURL = [NSURL URLWithString:urlStr];
        if (nsURL != nil) {
            [ctrl.webView loadRequest:[NSURLRequest requestWithURL:nsURL]];
        }
    });
    return 0;
}

int edzet_wk_reload(const char *tab_id, int ignore_cache) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return -1;
    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) return;
        if (ignore_cache) {
            [ctrl.webView reloadFromOrigin];
        } else {
            [ctrl.webView reload];
        }
    });
    return 0;
}

int edzet_wk_stop(const char *tab_id) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return -1;
    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) return;
        [ctrl.webView stopLoading];
    });
    return 0;
}

int edzet_wk_go_back(const char *tab_id) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return -1;
    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) return;
        if (ctrl.webView.canGoBack) {
            [ctrl.webView goBack];
        }
    });
    return 0;
}

int edzet_wk_go_forward(const char *tab_id) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return -1;
    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) return;
        if (ctrl.webView.canGoForward) {
            [ctrl.webView goForward];
        }
    });
    return 0;
}

int edzet_wk_set_zoom(const char *tab_id, double zoom) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return -1;
    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) return;
        ctrl.webView.pageZoom = zoom;
    });
    return 0;
}

int edzet_wk_set_appearance(const char *tab_id, const char *appearance) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return -1;
    NSString *appStr = appearance ? [NSString stringWithUTF8String:appearance] : @"system";
    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) return;
        ctrl.webView.appearance = edzet_wk_ns_appearance(appStr);
    });
    return 0;
}

int edzet_wk_set_custom_user_agent(const char *tab_id, const char *ua) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return -1;
    NSString *uaStr = (ua != NULL && ua[0] != '\0') ? [NSString stringWithUTF8String:ua] : nil;
    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) return;
        ctrl.webView.customUserAgent = uaStr; // nil restores native WebKit quirks
    });
    return 0;
}

int edzet_wk_set_bounds(const char *tab_id,
                        double x,
                        double y,
                        double width,
                        double height,
                        const double *chrome) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return 0;
    if (width < 0) width = 0;
    if (height < 0) height = 0;

    BOOL schedule = NO;
    pthread_mutex_lock(&g_wk_lock);
    ctrl.x = x;
    ctrl.y = y;
    ctrl.width = width;
    ctrl.height = height;
    if (chrome != NULL) {
        memcpy([ctrl chromeBuffer], chrome, sizeof(double) * EDZET_WK_CHROME_VALUES);
    }
    if (ctrl.visible && !ctrl.geometryPending) {
        ctrl.geometryPending = YES;
        schedule = YES;
    }
    pthread_mutex_unlock(&g_wk_lock);

    if (schedule) {
        edzet_wk_main_async(^{
            [ctrl syncGeometryOnMain];
        });
    }
    return 0;
}

int edzet_wk_set_visible(const char *tab_id, int visible) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return 0;
    BOOL vis = visible != 0;

    BOOL schedule = NO;
    pthread_mutex_lock(&g_wk_lock);
    if (ctrl.visible != vis) {
        ctrl.visible = vis;
        if (!ctrl.geometryPending) {
            ctrl.geometryPending = YES;
            schedule = YES;
        }
    }
    pthread_mutex_unlock(&g_wk_lock);

    if (schedule) {
        edzet_wk_main_async(^{
            [ctrl syncGeometryOnMain];
        });
    }
    return 0;
}

int edzet_wk_resolve_jsdialog(const char *tab_id, int accept, const char *prompt_text) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) return 0;
    NSString *promptCopy = prompt_text ? [NSString stringWithUTF8String:prompt_text] : @"";
    BOOL ok = accept != 0;
    edzet_wk_main_async(^{
        [ctrl resolveDialogOnMainWithAccept:ok promptText:promptCopy];
    });
    return 0;
}

void edzet_wk_call_async_js(int64_t req_id,
                            const char *tab_id,
                            int world,
                            const char *script,
                            const char *args_json) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil || script == NULL) {
        edzet_wk_reply_error(req_id, @"WebKit tab not found");
        return;
    }
    NSString *scriptStr = [NSString stringWithUTF8String:script];
    if (scriptStr == nil) {
        edzet_wk_reply_error(req_id, @"invalid UTF-8 in JavaScript script");
        return;
    }
    NSString *argsStr = nil;
    if (args_json != NULL && args_json[0] != '\0') {
        argsStr = [NSString stringWithUTF8String:args_json];
        if (argsStr == nil) {
            edzet_wk_reply_error(req_id, @"invalid UTF-8 in JavaScript arguments");
            return;
        }
    }

    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) {
            edzet_wk_reply_error(req_id, @"WebKit tab is closed");
            return;
        }
        NSDictionary *argsDict = @{};
        if (argsStr.length > 0) {
            NSData *d = [argsStr dataUsingEncoding:NSUTF8StringEncoding];
            NSError *parseErr = nil;
            id parsed = d ? [NSJSONSerialization JSONObjectWithData:d options:0 error:&parseErr] : nil;
            if ([parsed isKindOfClass:[NSDictionary class]]) {
                argsDict = (NSDictionary *)parsed;
            }
        }
        WKContentWorld *targetWorld = (world == EDZET_WK_WORLD_PAGE)
            ? WKContentWorld.pageWorld
            : WKContentWorld.defaultClientWorld;

        [ctrl.webView callAsyncJavaScript:scriptStr
                                arguments:argsDict
                                  inFrame:nil
                           inContentWorld:targetWorld
                        completionHandler:^(id result, NSError *error) {
            if (error != nil) {
                NSString *jsMsg = error.userInfo[@"WKJavaScriptExceptionMessage"];
                NSString *msg = (jsMsg.length > 0) ? jsMsg : (error.localizedDescription ?: @"JavaScript error");
                edzet_wk_reply_error(req_id, msg);
                return;
            }
            if (result == nil || result == [NSNull null]) {
                edzet_wk_reply_string(req_id, @"");
                return;
            }
            if ([result isKindOfClass:[NSString class]]) {
                edzet_wk_reply_string(req_id, (NSString *)result);
                return;
            }
            if ([NSJSONSerialization isValidJSONObject:result]) {
                NSData *jsonData = [NSJSONSerialization dataWithJSONObject:result options:0 error:nil];
                if (jsonData != nil) {
                    edzet_wk_reply_bytes(req_id, jsonData.bytes, jsonData.length);
                    return;
                }
            }
            edzet_wk_reply_string(req_id, [result description]);
        }];
    });
}

void edzet_wk_capture_snapshot(int64_t req_id,
                               const char *tab_id,
                               int quality,
                               int max_width,
                               int max_height) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) {
        edzet_wk_reply_error(req_id, @"WebKit tab not found");
        return;
    }
    if (quality < 40) quality = 40;
    if (quality > 95) quality = 95;
    double qualityFloat = (double)quality / 100.0;

    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) {
            edzet_wk_reply_error(req_id, @"WebKit tab is closed");
            return;
        }
        WKSnapshotConfiguration *cfg = [[WKSnapshotConfiguration alloc] init];
        cfg.afterScreenUpdates = YES;
        if (max_width > 0 && NSWidth(ctrl.webView.bounds) > 0) {
            CGFloat bw = NSWidth(ctrl.webView.bounds);
            CGFloat bh = NSHeight(ctrl.webView.bounds);
            CGFloat targetW = bw;
            if (targetW > max_width) targetW = max_width;
            if (max_height > 0 && bh > 0) {
                CGFloat scaleH = (CGFloat)max_height / bh;
                if (scaleH < 1.0 && bw * scaleH < targetW) {
                    targetW = bw * scaleH;
                }
            }
            if (targetW >= 1.0 && targetW < bw) {
                cfg.snapshotWidth = @(targetW);
            }
        }

        [ctrl.webView takeSnapshotWithConfiguration:cfg
                                  completionHandler:^(NSImage *snapshotImage, NSError *error) {
            if (error != nil || snapshotImage == nil) {
                edzet_wk_reply_error(req_id, error.localizedDescription ?: @"WebKit snapshot failed");
                return;
            }
            NSBitmapImageRep *rep = nil;
            CGImageRef cgImg = [snapshotImage CGImageForProposedRect:NULL context:nil hints:nil];
            if (cgImg != NULL) {
                rep = [[NSBitmapImageRep alloc] initWithCGImage:cgImg];
            } else {
                NSData *tiff = [snapshotImage TIFFRepresentation];
                if (tiff != nil) {
                    rep = [NSBitmapImageRep imageRepWithData:tiff];
                }
            }
            if (rep == nil) {
                edzet_wk_reply_error(req_id, @"failed to encode WebKit snapshot");
                return;
            }
            NSData *jpeg = [rep representationUsingType:NSBitmapImageFileTypeJPEG
                                             properties:@{NSImageCompressionFactor: @(qualityFloat)}];
            if (jpeg == nil || jpeg.length == 0) {
                edzet_wk_reply_error(req_id, @"failed to encode WebKit snapshot as JPEG");
                return;
            }
            edzet_wk_reply_bytes(req_id, jpeg.bytes, jpeg.length);
        }];
    });
}

void edzet_wk_capture_screenshot(int64_t req_id,
                                 const char *tab_id,
                                 int format,
                                 int quality,
                                 int has_rect,
                                 double x,
                                 double y,
                                 double width,
                                 double height) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) {
        edzet_wk_reply_error(req_id, @"WebKit tab not found");
        return;
    }
    if (quality < 1) quality = 85;
    if (quality > 100) quality = 100;
    double qualityFloat = (double)quality / 100.0;
    BOOL useJPEG = (format == 1);

    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) {
            edzet_wk_reply_error(req_id, @"WebKit tab is closed");
            return;
        }
        WKSnapshotConfiguration *cfg = [[WKSnapshotConfiguration alloc] init];
        cfg.afterScreenUpdates = YES;
        if (has_rect != 0 && width > 0 && height > 0) {
            CGRect viewBounds = ctrl.webView.bounds;
            CGFloat zoom = ctrl.webView.pageZoom;
            if (zoom <= 0.0) zoom = 1.0;
            CGRect scaled = CGRectMake(x * zoom, y * zoom, width * zoom, height * zoom);
            CGRect target = CGRectIntersection(viewBounds, scaled);
            if (CGRectIsEmpty(target) || target.size.width < 1.0 || target.size.height < 1.0) {
                edzet_wk_reply_error(req_id, @"requested screenshot region is outside the visible viewport");
                return;
            }
            cfg.rect = target;
        }

        [ctrl.webView takeSnapshotWithConfiguration:cfg
                                  completionHandler:^(NSImage *snapshotImage, NSError *error) {
            if (error != nil || snapshotImage == nil) {
                edzet_wk_reply_error(req_id, error.localizedDescription ?: @"WebKit screenshot failed");
                return;
            }
            NSBitmapImageRep *rep = nil;
            CGImageRef cgImg = [snapshotImage CGImageForProposedRect:NULL context:nil hints:nil];
            if (cgImg != NULL) {
                rep = [[NSBitmapImageRep alloc] initWithCGImage:cgImg];
            } else {
                NSData *tiff = [snapshotImage TIFFRepresentation];
                if (tiff != nil) {
                    rep = [NSBitmapImageRep imageRepWithData:tiff];
                }
            }
            if (rep == nil) {
                edzet_wk_reply_error(req_id, @"failed to encode WebKit screenshot");
                return;
            }
            NSData *encoded = nil;
            if (useJPEG) {
                encoded = [rep representationUsingType:NSBitmapImageFileTypeJPEG
                                            properties:@{NSImageCompressionFactor: @(qualityFloat)}];
            } else {
                encoded = [rep representationUsingType:NSBitmapImageFileTypePNG
                                            properties:@{}];
            }
            if (encoded == nil || encoded.length == 0) {
                edzet_wk_reply_error(req_id, @"failed to encode WebKit screenshot image");
                return;
            }
            if (encoded.length > (16U << 20)) {
                edzet_wk_reply_error(req_id, @"screenshot exceeds 16 MiB limit");
                return;
            }
            edzet_wk_reply_bytes(req_id, encoded.bytes, encoded.length);
        }];
    });
}

void edzet_wk_find_in_page(int64_t req_id,
                           const char *tab_id,
                           const char *query,
                           int forward,
                           int match_case) {
    EdzetWKTabController *ctrl = edzet_wk_lookup_tab(tab_id);
    if (ctrl == nil) {
        edzet_wk_reply_error(req_id, @"WebKit tab not found");
        return;
    }
    NSString *qStr = query ? [NSString stringWithUTF8String:query] : @"";
    BOOL backwards = (forward == 0);
    BOOL caseSensitive = (match_case != 0);

    edzet_wk_main_async(^{
        if (ctrl.closed || ctrl.webView == nil) {
            edzet_wk_reply_error(req_id, @"WebKit tab is closed");
            return;
        }
        if (qStr.length == 0) {
            edzet_wk_reply_string(req_id, @"{\"found\":false}");
            return;
        }
        WKFindConfiguration *cfg = [[WKFindConfiguration alloc] init];
        cfg.backwards = backwards;
        cfg.caseSensitive = caseSensitive;
        cfg.wraps = YES;
        [ctrl.webView findString:qStr
               withConfiguration:cfg
               completionHandler:^(WKFindResult *result) {
            NSString *json = result.matchFound ? @"{\"found\":true}" : @"{\"found\":false}";
            edzet_wk_reply_string(req_id, json);
        }];
    });
}

void edzet_wk_get_cookies(int64_t req_id) {
    edzet_wk_main_async(^{
        if (atomic_load(&g_wk_ready) == 0 || g_wk_data_store == nil) {
            edzet_wk_reply_string(req_id, @"[]");
            return;
        }
        [g_wk_data_store.httpCookieStore getAllCookies:^(NSArray<NSHTTPCookie *> *cookies) {
            NSMutableArray *arr = [NSMutableArray arrayWithCapacity:cookies.count];
            for (NSHTTPCookie *c in cookies) {
                double exp = c.expiresDate ? [c.expiresDate timeIntervalSince1970] : 0.0;
                [arr addObject:@{
                    @"name": c.name ?: @"",
                    @"value": c.value ?: @"",
                    @"domain": c.domain ?: @"",
                    @"path": c.path ?: @"/",
                    @"secure": @(c.isSecure),
                    @"httpOnly": @(c.isHTTPOnly),
                    @"expiresAt": @(exp),
                }];
            }
            NSData *data = [NSJSONSerialization dataWithJSONObject:arr options:0 error:nil];
            if (data != nil) {
                edzet_wk_reply_bytes(req_id, data.bytes, data.length);
            } else {
                edzet_wk_reply_string(req_id, @"[]");
            }
        }];
    });
}

void edzet_wk_clear_browsing_data(int64_t req_id) {
    edzet_wk_main_async(^{
        if (atomic_load(&g_wk_ready) == 0 || g_wk_data_store == nil) {
            edzet_wk_reply_string(req_id, @"");
            return;
        }
        NSSet<NSString *> *allTypes = [WKWebsiteDataStore allWebsiteDataTypes];
        [g_wk_data_store removeDataOfTypes:allTypes
                             modifiedSince:[NSDate distantPast]
                         completionHandler:^{
            edzet_wk_reply_string(req_id, @"");
        }];
    });
}

static void edzet_wk_swap_content_rule_list_on_main(int kind, WKContentRuleList *newList) {
    WKContentRuleList *oldList = (kind == EDZET_WK_RULES_SECURITY) ? g_wk_security_rules : g_wk_adblock_rules;
    if (kind == EDZET_WK_RULES_SECURITY) {
        g_wk_security_rules = newList;
    } else {
        g_wk_adblock_rules = newList;
    }

    NSArray<EdzetWKTabController *> *allTabs = nil;
    pthread_mutex_lock(&g_wk_lock);
    if (g_wk_tabs != nil) {
        allTabs = [g_wk_tabs allValues];
    }
    pthread_mutex_unlock(&g_wk_lock);

    for (EdzetWKTabController *ctrl in allTabs) {
        if (ctrl.closed || ctrl.webView == nil) continue;
        WKUserContentController *ucc = ctrl.webView.configuration.userContentController;
        if (ucc == nil) continue;
        if (oldList != nil) {
            [ucc removeContentRuleList:oldList];
        }
        if (newList != nil) {
            [ucc addContentRuleList:newList];
        }
    }
}

void edzet_wk_set_content_rules(int64_t req_id,
                                int kind,
                                const char *identifier,
                                const char *rules_json) {
    NSString *ident = nil;
    if (identifier != NULL && identifier[0] != '\0') {
        ident = [NSString stringWithUTF8String:identifier];
        if (ident == nil) {
            edzet_wk_reply_error(req_id, @"invalid UTF-8 in content rules identifier");
            return;
        }
    } else {
        ident = (kind == EDZET_WK_RULES_SECURITY ? @"edzet-security-loopback" : @"edzet-adblock");
    }
    NSString *jsonStr = @"";
    if (rules_json != NULL) {
        jsonStr = [NSString stringWithUTF8String:rules_json];
        if (jsonStr == nil) {
            edzet_wk_reply_error(req_id, @"invalid UTF-8 in content rules JSON");
            return;
        }
    }

    edzet_wk_main_async(^{
        if (atomic_load(&g_wk_ready) == 0) {
            edzet_wk_reply_error(req_id, @"WebKit bridge is not initialized");
            return;
        }
        uint64_t seq = 0;
        if (kind == EDZET_WK_RULES_SECURITY) {
            seq = ++g_wk_security_rules_seq;
        } else {
            seq = ++g_wk_adblock_rules_seq;
        }
        NSString *trimmed = [jsonStr stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
        if (trimmed.length == 0 || [trimmed isEqualToString:@"[]"]) {
            edzet_wk_swap_content_rule_list_on_main(kind, nil);
            edzet_wk_reply_string(req_id, @"");
            return;
        }

        [[WKContentRuleListStore defaultStore] compileContentRuleListForIdentifier:ident
                                                            encodedContentRuleList:trimmed
                                                                 completionHandler:^(WKContentRuleList *list, NSError *error) {
            if (error != nil || list == nil) {
                edzet_wk_reply_error(req_id, error.localizedDescription ?: @"failed to compile WKContentRuleList");
                return;
            }
            if (atomic_load(&g_wk_ready) != 0) {
                uint64_t currentSeq = (kind == EDZET_WK_RULES_SECURITY)
                    ? g_wk_security_rules_seq
                    : g_wk_adblock_rules_seq;
                if (seq == currentSeq) {
                    edzet_wk_swap_content_rule_list_on_main(kind, list);
                }
            }
            edzet_wk_reply_string(req_id, @"");
        }];
    });
}
