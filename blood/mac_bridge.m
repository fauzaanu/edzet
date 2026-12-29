#import "mac_bridge.h"

#import <AVFoundation/AVFoundation.h>
#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>
#import <Foundation/Foundation.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#import <WebKit/WebKit.h>

#include <limits.h>
#include <mach-o/dyld.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/wait.h>
#include <unistd.h>

// ============================================================================
// Utility helpers
// ============================================================================

static NSString *EdzetCanonicalOrigin(NSURL *url) {
    if (!url) return nil;
    NSString *scheme = url.scheme.lowercaseString;
    NSString *host = url.host.lowercaseString;
    if (!scheme.length || !host.length) return nil;
    if (![scheme isEqualToString:@"http"] && ![scheme isEqualToString:@"https"]) {
        return nil;
    }
    NSNumber *port = url.port;
    if (port) {
        NSInteger p = port.integerValue;
        BOOL isDefault = ([scheme isEqualToString:@"http"] && p == 80) ||
                         ([scheme isEqualToString:@"https"] && p == 443);
        if (!isDefault) {
            return [NSString stringWithFormat:@"%@://%@:%ld", scheme, host, (long)p];
        }
    }
    return [NSString stringWithFormat:@"%@://%@", scheme, host];
}

static BOOL EdzetIsAllowedExternalURL(NSURL *url) {
    if (!url) return NO;
    NSString *scheme = url.scheme.lowercaseString;
    if ([scheme isEqualToString:@"http"] || [scheme isEqualToString:@"https"]) {
        return url.host.length > 0;
    }
    if ([scheme isEqualToString:@"mailto"]) {
        return url.resourceSpecifier.length > 0;
    }
    return NO;
}

static BOOL EdzetIsEdzetOrigin(NSURL *url, NSString *allowedOrigin) {
    if (!url || !allowedOrigin.length) return NO;
    NSString *origin = EdzetCanonicalOrigin(url);
    return origin != nil && [origin isEqualToString:allowedOrigin];
}

static BOOL EdzetIsAudienceURL(NSURL *url, NSString *allowedOrigin) {
    if (!EdzetIsEdzetOrigin(url, allowedOrigin)) return NO;
    return [url.fragment isEqualToString:@"edzet-audience"];
}

static void EdzetTerminateCore(pid_t pid) {
    if (pid <= 1) return;
    if (kill(pid, 0) != 0) return;
    kill(pid, SIGTERM);
    for (int i = 0; i < 20; i++) {
        if (kill(pid, 0) != 0) return;
        usleep(50000); // 50ms
    }
    kill(pid, SIGKILL);
}

static NSArray<UTType *> *EdzetContentTypesFromFilters(id rawFilters) {
    if (![rawFilters isKindOfClass:[NSArray class]]) return @[];
    NSMutableArray<UTType *> *types = [NSMutableArray array];
    for (id item in (NSArray *)rawFilters) {
        if (![item isKindOfClass:[NSDictionary class]]) continue;
        NSDictionary *dict = (NSDictionary *)item;
        id exts = dict[@"extensions"];
        if ([exts isKindOfClass:[NSArray class]]) {
            for (id extObj in (NSArray *)exts) {
                if (![extObj isKindOfClass:[NSString class]]) continue;
                NSString *ext = [(NSString *)extObj stringByTrimmingCharactersInSet:
                                 [NSCharacterSet characterSetWithCharactersInString:@" *. \t\r\n"]];
                if (!ext.length) continue;
                UTType *ut = [UTType typeWithFilenameExtension:ext];
                if (ut) [types addObject:ut];
            }
        }
    }
    return types;
}

// ============================================================================
// Executable path helper
// ============================================================================

int32_t blood_shell_exe_path(uint8_t *out_buf, size_t out_len) {
    if (!out_buf || out_len == 0) return -1;
    uint32_t size = 0;
    _NSGetExecutablePath(NULL, &size);
    if (size == 0 || size > 16384) return -1;
    char *raw = (char *)malloc(size);
    if (!raw) return -1;
    if (_NSGetExecutablePath(raw, &size) != 0) {
        free(raw);
        return -1;
    }
    char resolved[PATH_MAX];
    const char *src = realpath(raw, resolved) ? resolved : raw;
    size_t n = strlen(src);
    if (n > out_len) {
        free(raw);
        return -1;
    }
    memcpy(out_buf, src, n);
    free(raw);
    return (int32_t)n;
}

// ============================================================================
// Strictly headless smoke verifier (Foundation-only, zero GUI windows)
// ============================================================================

@interface EdzetSmokeWSDelegate : NSObject <NSURLSessionWebSocketDelegate>
@property (nonatomic, strong) dispatch_semaphore_t openSem;
@property (nonatomic, assign) BOOL opened;
@property (nonatomic, copy) NSString *errorMessage;
@end

@implementation EdzetSmokeWSDelegate

- (void)URLSession:(NSURLSession *)session
     webSocketTask:(NSURLSessionWebSocketTask *)webSocketTask
didOpenWithProtocol:(NSString *)protocol {
    (void)session;
    (void)webSocketTask;
    (void)protocol;
    self.opened = YES;
    if (self.openSem) dispatch_semaphore_signal(self.openSem);
}

- (void)URLSession:(NSURLSession *)session
              task:(NSURLSessionTask *)task
didCompleteWithError:(NSError *)error {
    (void)session;
    (void)task;
    if (error && !self.opened) {
        self.errorMessage = error.localizedDescription;
        if (self.openSem) dispatch_semaphore_signal(self.openSem);
    }
}

@end

int32_t blood_shell_headless_smoke(
    const char *url_cstr,
    const char *shell_ws_cstr,
    const char *shell_token_cstr
) {
    @autoreleasepool {
        if (!url_cstr || !shell_ws_cstr || !shell_token_cstr) {
            fprintf(stderr, "[edzet-blood] smoke: null argument\n");
            return 1;
        }
        NSURL *httpURL = [NSURL URLWithString:[NSString stringWithUTF8String:url_cstr]];
        NSURL *wsURL = [NSURL URLWithString:[NSString stringWithUTF8String:shell_ws_cstr]];
        NSString *token = [NSString stringWithUTF8String:shell_token_cstr];
        if (!httpURL || !wsURL || !token.length) {
            fprintf(stderr, "[edzet-blood] smoke: invalid URL or token\n");
            return 2;
        }

        // 1. Verify HTTP GET returns 200 OK with HTML
        NSURLSessionConfiguration *httpCfg = [NSURLSessionConfiguration ephemeralSessionConfiguration];
        httpCfg.timeoutIntervalForRequest = 10.0;
        NSURLSession *httpSession = [NSURLSession sessionWithConfiguration:httpCfg];

        __block NSInteger statusCode = 0;
        __block NSData *bodyData = nil;
        __block NSError *httpErr = nil;
        dispatch_semaphore_t httpSem = dispatch_semaphore_create(0);

        NSURLSessionDataTask *dataTask = [httpSession dataTaskWithURL:httpURL
                                                    completionHandler:^(NSData *data, NSURLResponse *response, NSError *error) {
            if ([response isKindOfClass:[NSHTTPURLResponse class]]) {
                statusCode = ((NSHTTPURLResponse *)response).statusCode;
            }
            bodyData = data;
            httpErr = error;
            dispatch_semaphore_signal(httpSem);
        }];
        [dataTask resume];
        long waited = dispatch_semaphore_wait(httpSem, dispatch_time(DISPATCH_TIME_NOW, 10 * NSEC_PER_SEC));
        [httpSession invalidateAndCancel];

        if (waited != 0 || httpErr != nil || statusCode != 200 || bodyData.length == 0) {
            fprintf(stderr, "[edzet-blood] smoke HTTP check failed: waited=%ld status=%ld len=%lu err=%s\n",
                    waited, (long)statusCode, (unsigned long)bodyData.length,
                    httpErr ? httpErr.localizedDescription.UTF8String : "none");
            return 3;
        }
        NSString *html = [[NSString alloc] initWithData:bodyData encoding:NSUTF8StringEncoding];
        if (!html || ([html rangeOfString:@"<html" options:NSCaseInsensitiveSearch].location == NSNotFound &&
                      [html rangeOfString:@"<!doctype" options:NSCaseInsensitiveSearch].location == NSNotFound)) {
            fprintf(stderr, "[edzet-blood] smoke HTTP body did not look like HTML\n");
            return 4;
        }

        // 2. Verify authenticated WebSocket upgrade + ping/pong on /edzet-shell/ws
        EdzetSmokeWSDelegate *wsDel = [[EdzetSmokeWSDelegate alloc] init];
        wsDel.openSem = dispatch_semaphore_create(0);

        NSURLSessionConfiguration *wsCfg = [NSURLSessionConfiguration ephemeralSessionConfiguration];
        wsCfg.timeoutIntervalForRequest = 10.0;
        NSURLSession *wsSession = [NSURLSession sessionWithConfiguration:wsCfg
                                                                delegate:wsDel
                                                           delegateQueue:nil];
        NSMutableURLRequest *wsReq = [NSMutableURLRequest requestWithURL:wsURL];
        [wsReq setValue:token forHTTPHeaderField:@"X-Edzet-Shell-Token"];

        NSURLSessionWebSocketTask *wsTask = [wsSession webSocketTaskWithRequest:wsReq];
        [wsTask resume];

        long wsWaited = dispatch_semaphore_wait(wsDel.openSem, dispatch_time(DISPATCH_TIME_NOW, 10 * NSEC_PER_SEC));
        if (wsWaited != 0 || !wsDel.opened) {
            fprintf(stderr, "[edzet-blood] smoke Shell WS open failed: waited=%ld err=%s\n",
                    wsWaited, wsDel.errorMessage ? wsDel.errorMessage.UTF8String : "timeout");
            [wsSession invalidateAndCancel];
            return 5;
        }

        __block NSError *pongErr = nil;
        dispatch_semaphore_t pongSem = dispatch_semaphore_create(0);
        [wsTask sendPingWithPongReceiveHandler:^(NSError * _Nullable error) {
            pongErr = error;
            dispatch_semaphore_signal(pongSem);
        }];
        long pongWaited = dispatch_semaphore_wait(pongSem, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC));

        [wsTask cancelWithCloseCode:NSURLSessionWebSocketCloseCodeNormalClosure reason:nil];
        [wsSession finishTasksAndInvalidate];

        if (pongWaited != 0 || pongErr != nil) {
            fprintf(stderr, "[edzet-blood] smoke Shell WS ping/pong failed: waited=%ld err=%s\n",
                    pongWaited, pongErr ? pongErr.localizedDescription.UTF8String : "timeout");
            return 6;
        }
        return 0;
    }
}

// ============================================================================
// Embedded WKWebView browser tab model
// ============================================================================

@interface EdzetBrowserTab : NSObject
@property (nonatomic, copy) NSString *tabId;
@property (nonatomic, copy) NSString *instanceToken;
@property (nonatomic, strong) WKWebView *webView;
@property (nonatomic, assign) NSRect cssBounds;
@property (nonatomic, assign) BOOL visible;
@property (nonatomic, assign) double zoom;
@property (nonatomic, assign) BOOL muted;
@property (nonatomic, copy) NSString *lastURL;
@property (nonatomic, copy) NSString *lastTitle;
@end

@implementation EdzetBrowserTab
@end

// ============================================================================
// Offscreen HTML print helper
// ============================================================================

@interface EdzetPrintJob : NSObject <WKNavigationDelegate>
@property (nonatomic, strong) WKWebView *webView;
@property (nonatomic, weak) NSWindow *hostWindow;
@property (nonatomic, copy) void (^completion)(BOOL ok, NSString * _Nullable errMsg);
@end

@implementation EdzetPrintJob

- (void)startWithHTML:(NSString *)html {
    WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
    cfg.defaultWebpagePreferences.allowsContentJavaScript = NO;
    self.webView = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 816, 1056) configuration:cfg];
    self.webView.navigationDelegate = self;
    [self.webView loadHTMLString:html baseURL:nil];
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    (void)navigation;
    NSPrintInfo *printInfo = [[NSPrintInfo sharedPrintInfo] copy];
    printInfo.horizontallyCentered = YES;
    printInfo.verticallyCentered = NO;
    NSPrintOperation *op = [webView printOperationWithPrintInfo:printInfo];
    op.showsPrintPanel = YES;
    op.showsProgressPanel = YES;
    if (self.hostWindow) {
        [op runOperationModalForWindow:self.hostWindow
                              delegate:self
                        didRunSelector:@selector(printOperationDidRun:success:contextInfo:)
                           contextInfo:NULL];
    } else {
        BOOL ok = [op runOperation];
        if (self.completion) {
            self.completion(ok, nil);
            self.completion = nil;
        }
    }
}

- (void)printOperationDidRun:(NSPrintOperation *)op success:(BOOL)success contextInfo:(void *)ctx {
    (void)op;
    (void)ctx;
    if (self.completion) {
        self.completion(success, nil);
        self.completion = nil;
    }
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)webView;
    (void)navigation;
    if (self.completion) {
        self.completion(NO, error.localizedDescription ?: @"print navigation failed");
        self.completion = nil;
    }
}

- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)webView;
    (void)navigation;
    if (self.completion) {
        self.completion(NO, error.localizedDescription ?: @"print load failed");
        self.completion = nil;
    }
}

@end

// ============================================================================
// Main Cocoa + WKWebView + ShellBridge App Delegate
// ============================================================================

@interface EdzetBloodAppDelegate : NSObject <
    NSApplicationDelegate,
    NSWindowDelegate,
    WKNavigationDelegate,
    WKUIDelegate,
    WKScriptMessageHandler,
    NSURLSessionWebSocketDelegate
>

@property (nonatomic, copy) NSString *coreURLString;
@property (nonatomic, copy) NSString *allowedOrigin;
@property (nonatomic, copy) NSString *shellWSURLString;
@property (nonatomic, copy) NSString *shellToken;
@property (nonatomic, assign) pid_t corePID;

@property (nonatomic, strong) NSWindow *mainWindow;
@property (nonatomic, strong) WKWebView *mainWebView;
@property (nonatomic, strong) NSMutableArray<NSWindow *> *audienceWindows;
@property (nonatomic, strong) NSMutableArray<EdzetPrintJob *> *activePrintJobs;

// Shell WebSocket bridge
@property (nonatomic, strong) NSURLSession *wsSession;
@property (nonatomic, strong) NSURLSessionWebSocketTask *wsTask;
@property (nonatomic, assign) BOOL wsConnected;
@property (nonatomic, assign) BOOL isQuitting;
@property (nonatomic, assign) BOOL allowWindowClose;
@property (nonatomic, assign) uint64_t nextShellReqID;
@property (nonatomic, strong) NSMutableDictionary<NSString *, void (^)(id _Nullable result, NSString * _Nullable err)> *pendingGoRequests;
@property (nonatomic, strong) NSMutableArray<NSDictionary *> *pendingNotifications;

// Embedded WKWebView browser tabs
@property (nonatomic, strong) NSMutableDictionary<NSString *, EdzetBrowserTab *> *browserTabs;
@property (nonatomic, strong) NSMapTable<WKWebView *, EdzetBrowserTab *> *tabsByWebView;

// Native macOS Screen Recorder status-bar item
@property (nonatomic, strong) NSStatusItem *recorderStatusItem;
@property (nonatomic, copy) NSString *recorderStatus;

// Signal dispatch sources
@property (nonatomic, strong) dispatch_source_t sigTermSource;
@property (nonatomic, strong) dispatch_source_t sigIntSource;

@end

@implementation EdzetBloodAppDelegate

- (instancetype)initWithURL:(NSString *)url
                    shellWS:(NSString *)shellWS
                 shellToken:(NSString *)shellToken
                    corePID:(pid_t)corePID {
    self = [super init];
    if (self) {
        _coreURLString = [url copy];
        _allowedOrigin = EdzetCanonicalOrigin([NSURL URLWithString:url]) ?: @"";
        _shellWSURLString = [shellWS copy];
        _shellToken = [shellToken copy];
        _corePID = corePID;
        _audienceWindows = [NSMutableArray array];
        _activePrintJobs = [NSMutableArray array];
        _pendingGoRequests = [NSMutableDictionary dictionary];
        _pendingNotifications = [NSMutableArray array];
        _browserTabs = [NSMutableDictionary dictionary];
        _tabsByWebView = [NSMapTable weakToWeakObjectsMapTable];
        _recorderStatus = @"idle";
    }
    return self;
}

#pragma mark - App Lifecycle

- (void)applicationDidFinishLaunching:(NSNotification *)notification {
    (void)notification;
    [self installSignalHandlers];
    [self loadAppIcon];
    [self buildMainMenu];
    [self buildMainWindow];
    [self connectShellBridge];
    [NSApp activateIgnoringOtherApps:YES];
}

- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender {
    (void)sender;
    return NO;
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)flag {
    (void)sender;
    if (!flag && self.mainWindow) {
        [self.mainWindow makeKeyAndOrderFront:nil];
    }
    return YES;
}

- (void)application:(NSApplication *)application openURLs:(NSArray<NSURL *> *)urls {
    (void)application;
    for (NSURL *u in urls) {
        NSString *scheme = u.scheme.lowercaseString;
        if ([scheme isEqualToString:@"edzet"] || [scheme isEqualToString:@"edzet-blood"]) {
            [self sendShellNotification:@"app.openUrl" params:@{@"url": u.absoluteString ?: @""}];
        } else if ([scheme isEqualToString:@"http"] || [scheme isEqualToString:@"https"]) {
            if (self.mainWindow) {
                [self.mainWindow makeKeyAndOrderFront:nil];
                [NSApp activateIgnoringOtherApps:YES];
            }
            [self sendShellNotification:@"app.openHttpUrl" params:@{@"url": u.absoluteString ?: @""}];
        }
    }
}

- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
    (void)sender;
    if (self.isQuitting || !self.wsConnected) {
        self.isQuitting = YES;
        self.allowWindowClose = YES;
        return NSTerminateNow;
    }
    __weak typeof(self) weakSelf = self;
    [self callGoMethod:@"app.beforeQuit" params:nil completion:^(id result, NSString *err) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf) return;
        BOOL allow = YES;
        if (!err && [result isKindOfClass:[NSDictionary class]]) {
            id v = result[@"allow"];
            if ([v isKindOfClass:[NSNumber class]]) {
                allow = [v boolValue];
            }
        }
        if (allow) {
            strongSelf.isQuitting = YES;
            strongSelf.allowWindowClose = YES;
        }
        [NSApp replyToApplicationShouldTerminate:allow];
    }];
    return NSTerminateLater;
}

- (void)applicationWillTerminate:(NSNotification *)notification {
    (void)notification;
    self.isQuitting = YES;
    [self removeRecorderTray];
    [self closeAllBrowserTabs];
    if (self.wsTask) {
        [self.wsTask cancelWithCloseCode:NSURLSessionWebSocketCloseCodeNormalClosure reason:nil];
        self.wsTask = nil;
    }
    if (self.wsSession) {
        [self.wsSession invalidateAndCancel];
        self.wsSession = nil;
    }
    EdzetTerminateCore(self.corePID);
}

- (void)installSignalHandlers {
    signal(SIGTERM, SIG_IGN);
    signal(SIGINT, SIG_IGN);
    __weak typeof(self) weakSelf = self;

    self.sigTermSource = dispatch_source_create(DISPATCH_SOURCE_TYPE_SIGNAL, SIGTERM, 0, dispatch_get_main_queue());
    dispatch_source_set_event_handler(self.sigTermSource, ^{
        weakSelf.isQuitting = YES;
        weakSelf.allowWindowClose = YES;
        [NSApp terminate:nil];
    });
    dispatch_resume(self.sigTermSource);

    self.sigIntSource = dispatch_source_create(DISPATCH_SOURCE_TYPE_SIGNAL, SIGINT, 0, dispatch_get_main_queue());
    dispatch_source_set_event_handler(self.sigIntSource, ^{
        weakSelf.isQuitting = YES;
        weakSelf.allowWindowClose = YES;
        [NSApp terminate:nil];
    });
    dispatch_resume(self.sigIntSource);
}

- (void)loadAppIcon {
    NSString *icnsPath = [[NSBundle mainBundle] pathForResource:@"AppIcon" ofType:@"icns"];
    if (icnsPath.length) {
        NSImage *img = [[NSImage alloc] initWithContentsOfFile:icnsPath];
        if (img) {
            [NSApp setApplicationIconImage:img];
        }
    }
}

#pragma mark - Native macOS Menu Bar

- (void)buildMainMenu {
    NSMenu *mainMenu = [[NSMenu alloc] initWithTitle:@"MainMenu"];

    // 1. Application Menu (Edzet Blood)
    NSMenuItem *appItem = [[NSMenuItem alloc] init];
    NSMenu *appMenu = [[NSMenu alloc] initWithTitle:@"Edzet Blood"];
    [appMenu addItemWithTitle:@"About Edzet Blood"
                       action:@selector(orderFrontStandardAboutPanel:)
                keyEquivalent:@""];
    [appMenu addItem:[NSMenuItem separatorItem]];
    NSMenuItem *hideItem = [appMenu addItemWithTitle:@"Hide Edzet Blood"
                                              action:@selector(hide:)
                                       keyEquivalent:@"h"];
    hideItem.keyEquivalentModifierMask = NSEventModifierFlagCommand;
    NSMenuItem *hideOthers = [appMenu addItemWithTitle:@"Hide Others"
                                                action:@selector(hideOtherApplications:)
                                         keyEquivalent:@"h"];
    hideOthers.keyEquivalentModifierMask = NSEventModifierFlagCommand | NSEventModifierFlagOption;
    [appMenu addItemWithTitle:@"Show All"
                       action:@selector(unhideAllApplications:)
                keyEquivalent:@""];
    [appMenu addItem:[NSMenuItem separatorItem]];
    [appMenu addItemWithTitle:@"Quit Edzet Blood"
                       action:@selector(terminate:)
                keyEquivalent:@"q"];
    appItem.submenu = appMenu;
    [mainMenu addItem:appItem];

    // 2. File Menu
    NSMenuItem *fileItem = [[NSMenuItem alloc] init];
    NSMenu *fileMenu = [[NSMenu alloc] initWithTitle:@"File"];
    [fileMenu addItemWithTitle:@"Close Window"
                        action:@selector(performClose:)
                 keyEquivalent:@"w"];
    fileItem.submenu = fileMenu;
    [mainMenu addItem:fileItem];

    // 3. Edit Menu
    NSMenuItem *editItem = [[NSMenuItem alloc] init];
    NSMenu *editMenu = [[NSMenu alloc] initWithTitle:@"Edit"];
    [editMenu addItemWithTitle:@"Undo" action:@selector(undo:) keyEquivalent:@"z"];
    NSMenuItem *redoItem = [editMenu addItemWithTitle:@"Redo" action:@selector(redo:) keyEquivalent:@"Z"];
    redoItem.keyEquivalentModifierMask = NSEventModifierFlagCommand | NSEventModifierFlagShift;
    [editMenu addItem:[NSMenuItem separatorItem]];
    [editMenu addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
    [editMenu addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
    [editMenu addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
    [editMenu addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];
    editItem.submenu = editMenu;
    [mainMenu addItem:editItem];

    // 4. View Menu
    NSMenuItem *viewItem = [[NSMenuItem alloc] init];
    NSMenu *viewMenu = [[NSMenu alloc] initWithTitle:@"View"];
    NSMenuItem *reloadItem = [viewMenu addItemWithTitle:@"Reload"
                                                 action:@selector(menuReload:)
                                          keyEquivalent:@"r"];
    reloadItem.target = self;
    [viewMenu addItem:[NSMenuItem separatorItem]];
    NSMenuItem *resetZoom = [viewMenu addItemWithTitle:@"Actual Size"
                                                action:@selector(menuZoomReset:)
                                         keyEquivalent:@"0"];
    resetZoom.target = self;
    NSMenuItem *zoomIn = [viewMenu addItemWithTitle:@"Zoom In"
                                             action:@selector(menuZoomIn:)
                                      keyEquivalent:@"="];
    zoomIn.target = self;
    NSMenuItem *zoomOut = [viewMenu addItemWithTitle:@"Zoom Out"
                                              action:@selector(menuZoomOut:)
                                       keyEquivalent:@"-"];
    zoomOut.target = self;
    [viewMenu addItem:[NSMenuItem separatorItem]];
    NSMenuItem *fsItem = [viewMenu addItemWithTitle:@"Toggle Full Screen"
                                             action:@selector(toggleFullScreen:)
                                      keyEquivalent:@"f"];
    fsItem.keyEquivalentModifierMask = NSEventModifierFlagControl | NSEventModifierFlagCommand;
    viewItem.submenu = viewMenu;
    [mainMenu addItem:viewItem];

    // 5. Window Menu
    NSMenuItem *winItem = [[NSMenuItem alloc] init];
    NSMenu *winMenu = [[NSMenu alloc] initWithTitle:@"Window"];
    [winMenu addItemWithTitle:@"Minimize" action:@selector(performMiniaturize:) keyEquivalent:@"m"];
    [winMenu addItemWithTitle:@"Zoom" action:@selector(performZoom:) keyEquivalent:@""];
    winItem.submenu = winMenu;
    [mainMenu addItem:winItem];

    [NSApp setMainMenu:mainMenu];
    [NSApp setWindowsMenu:winMenu];
}

- (void)menuReload:(id)sender {
    (void)sender;
    [self.mainWebView reload];
}

- (void)menuZoomReset:(id)sender {
    (void)sender;
    self.mainWebView.pageZoom = 1.0;
}

- (void)menuZoomIn:(id)sender {
    (void)sender;
    self.mainWebView.pageZoom = MIN(3.0, self.mainWebView.pageZoom + 0.1);
}

- (void)menuZoomOut:(id)sender {
    (void)sender;
    self.mainWebView.pageZoom = MAX(0.5, self.mainWebView.pageZoom - 0.1);
}

#pragma mark - Main NSWindow + WKWebView

- (void)buildMainWindow {
    NSRect frame = NSMakeRect(0, 0, 1440, 900);
    NSWindowStyleMask style = NSWindowStyleMaskTitled |
                              NSWindowStyleMaskClosable |
                              NSWindowStyleMaskMiniaturizable |
                              NSWindowStyleMaskResizable;
    self.mainWindow = [[NSWindow alloc] initWithContentRect:frame
                                                  styleMask:style
                                                    backing:NSBackingStoreBuffered
                                                      defer:NO];
    self.mainWindow.title = @"Edzet Blood";
    self.mainWindow.minSize = NSMakeSize(900, 600);
    self.mainWindow.delegate = self;
    [self.mainWindow center];

    WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
    cfg.mediaTypesRequiringUserActionForPlayback = WKAudiovisualMediaTypeNone;
    @try {
        [cfg.preferences setValue:@YES forKey:@"developerExtrasEnabled"];
    } @catch (NSException *ex) {
        (void)ex;
    }

    // Expose native clipboard & openExternal shim matching frontend/src/lib/core/runtime.ts
    WKUserContentController *ucc = cfg.userContentController;
    [ucc addScriptMessageHandler:self name:@"edzetBloodBridge"];
    NSString *bridgeJS =
        @"(function(){"
         "if(window.__edzetElectron)return;"
         "let nextId=1;const pending=new Map();"
         "window.__edzetBloodResolve=function(id,ok,val){"
         "  const p=pending.get(id);if(!p)return;pending.delete(id);"
         "  if(ok)p.resolve(val);else p.reject(new Error(String(val||'bridge error')));"
         "};"
         "function invoke(op,arg){"
         "  return new Promise(function(resolve,reject){"
         "    const id=nextId++;pending.set(id,{resolve,reject});"
         "    window.webkit.messageHandlers.edzetBloodBridge.postMessage({id:id,op:op,arg:arg});"
         "  });"
         "}"
         "Object.defineProperty(window,'__edzetElectron',{"
         "  value:Object.freeze({"
         "    platform:'darwin',"
         "    clipboardWriteText:function(t){return invoke('clipboardWriteText',String(t==null?'':t));},"
         "    clipboardReadText:function(){return invoke('clipboardReadText',null);},"
         "    openExternal:function(u){return invoke('openExternal',String(u==null?'':u));}"
         "  }),writable:false,configurable:false"
         "});"
         "})();";
    WKUserScript *script = [[WKUserScript alloc] initWithSource:bridgeJS
                                                  injectionTime:WKUserScriptInjectionTimeAtDocumentStart
                                               forMainFrameOnly:YES];
    [ucc addUserScript:script];

    NSView *content = self.mainWindow.contentView;
    self.mainWebView = [[WKWebView alloc] initWithFrame:content.bounds configuration:cfg];
    self.mainWebView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    self.mainWebView.navigationDelegate = self;
    self.mainWebView.UIDelegate = self;
    if (@available(macOS 13.3, *)) {
        self.mainWebView.inspectable = YES;
    }

    [content addSubview:self.mainWebView];

    NSURL *url = [NSURL URLWithString:self.coreURLString];
    if (url) {
        [self.mainWebView loadRequest:[NSURLRequest requestWithURL:url]];
    }
    [self.mainWindow makeKeyAndOrderFront:nil];
}

#pragma mark - WKScriptMessageHandler (native clipboard & external links)

- (void)userContentController:(WKUserContentController *)userContentController
      didReceiveScriptMessage:(WKScriptMessage *)message {
    (void)userContentController;
    if (message.webView != self.mainWebView || !message.frameInfo.isMainFrame) return;
    if (!EdzetIsEdzetOrigin(message.frameInfo.request.URL, self.allowedOrigin)) return;
    if (![message.body isKindOfClass:[NSDictionary class]]) return;

    NSDictionary *body = (NSDictionary *)message.body;
    NSNumber *reqId = body[@"id"];
    NSString *op = body[@"op"];
    id arg = body[@"arg"];
    if (![reqId isKindOfClass:[NSNumber class]] || ![op isKindOfClass:[NSString class]]) return;

    BOOL ok = YES;
    id result = [NSNull null];
    if ([op isEqualToString:@"clipboardWriteText"]) {
        NSString *text = [arg isKindOfClass:[NSString class]] ? (NSString *)arg : @"";
        NSPasteboard *pb = [NSPasteboard generalPasteboard];
        [pb clearContents];
        [pb setString:text forType:NSPasteboardTypeString];
        result = @YES;
    } else if ([op isEqualToString:@"clipboardReadText"]) {
        NSString *text = [[NSPasteboard generalPasteboard] stringForType:NSPasteboardTypeString] ?: @"";
        result = text;
    } else if ([op isEqualToString:@"openExternal"]) {
        NSString *raw = [arg isKindOfClass:[NSString class]] ? (NSString *)arg : @"";
        NSURL *u = [NSURL URLWithString:[raw stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]]];
        if (EdzetIsAllowedExternalURL(u)) {
            [[NSWorkspace sharedWorkspace] openURL:u];
            result = @YES;
        } else {
            ok = NO;
            result = @"disallowed external URL";
        }
    } else {
        ok = NO;
        result = @"unknown bridge op";
    }

    NSData *jsonVal = [NSJSONSerialization dataWithJSONObject:@[result] options:0 error:nil];
    NSString *arrStr = jsonVal ? [[NSString alloc] initWithData:jsonVal encoding:NSUTF8StringEncoding] : @"[null]";
    NSString *js = [NSString stringWithFormat:@"window.__edzetBloodResolve && window.__edzetBloodResolve(%@, %@, (%@)[0]);",
                    reqId, ok ? @"true" : @"false", arrStr];
    [self.mainWebView evaluateJavaScript:js completionHandler:nil];
}

#pragma mark - NSWindowDelegate

- (BOOL)windowShouldClose:(NSWindow *)sender {
    if (sender != self.mainWindow) {
        [self.audienceWindows removeObject:sender];
        return YES;
    }
    if (self.allowWindowClose || self.isQuitting || !self.wsConnected) {
        return YES;
    }
    __weak typeof(self) weakSelf = self;
    [self callGoMethod:@"window.closing" params:nil completion:^(id result, NSString *err) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf) return;
        BOOL allow = YES;
        if (!err && [result isKindOfClass:[NSDictionary class]]) {
            id v = result[@"allow"];
            if ([v isKindOfClass:[NSNumber class]]) {
                allow = [v boolValue];
            }
        }
        if (allow) {
            strongSelf.allowWindowClose = YES;
            [strongSelf.mainWindow close];
        }
    }];
    return NO;
}

- (void)windowDidResize:(NSNotification *)notification {
    if (notification.object == self.mainWindow) {
        [self relayoutAllBrowserTabs];
    }
}

#pragma mark - WKNavigationDelegate & WKUIDelegate (Main Window + Browser Tabs)

- (void)webView:(WKWebView *)webView
decidePolicyForNavigationAction:(WKNavigationAction *)navigationAction
decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
    NSURL *target = navigationAction.request.URL;

    // Embedded browser tab navigation policy
    EdzetBrowserTab *tab = [self.tabsByWebView objectForKey:webView];
    if (tab) {
        if (navigationAction.targetFrame.isMainFrame && target) {
            NSString *scheme = target.scheme.lowercaseString;
            BOOL isBlank = [target.absoluteString isEqualToString:@"about:blank"];
            if (!isBlank && ![scheme isEqualToString:@"http"] && ![scheme isEqualToString:@"https"]) {
                decisionHandler(WKNavigationActionPolicyCancel);
                return;
            }
            if (EdzetIsEdzetOrigin(target, self.allowedOrigin)) {
                decisionHandler(WKNavigationActionPolicyCancel);
                return;
            }
        }
        decisionHandler(WKNavigationActionPolicyAllow);
        return;
    }

    // Main studio window navigation policy
    if (webView == self.mainWebView) {
        if (!navigationAction.targetFrame.isMainFrame) {
            decisionHandler(WKNavigationActionPolicyAllow);
            return;
        }
        if (EdzetIsEdzetOrigin(target, self.allowedOrigin) ||
            [target.absoluteString isEqualToString:@"about:blank"]) {
            decisionHandler(WKNavigationActionPolicyAllow);
            return;
        }
        if (EdzetIsAllowedExternalURL(target)) {
            [[NSWorkspace sharedWorkspace] openURL:target];
        }
        decisionHandler(WKNavigationActionPolicyCancel);
        return;
    }

    // Audience secondary window
    if (EdzetIsEdzetOrigin(target, self.allowedOrigin)) {
        decisionHandler(WKNavigationActionPolicyAllow);
    } else {
        decisionHandler(WKNavigationActionPolicyCancel);
    }
}

- (WKWebView *)webView:(WKWebView *)webView
createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
   forNavigationAction:(WKNavigationAction *)navigationAction
        windowFeatures:(WKWindowFeatures *)windowFeatures {
    (void)windowFeatures;
    NSURL *target = navigationAction.request.URL;

    // Popup requested from an embedded browser tab -> notify Go to open a new tab
    EdzetBrowserTab *tab = [self.tabsByWebView objectForKey:webView];
    if (tab) {
        if (target && ([target.scheme.lowercaseString isEqualToString:@"http"] ||
                       [target.scheme.lowercaseString isEqualToString:@"https"]) &&
            !EdzetIsEdzetOrigin(target, self.allowedOrigin)) {
            [self sendShellNotification:@"browser.popupRequested" params:@{
                @"parentTabId": tab.tabId ?: @"",
                @"engine": @"chromium",
                @"instanceToken": tab.instanceToken ?: @"",
                @"url": target.absoluteString ?: @"",
                @"background": @NO,
                @"isOAuth": @NO,
                @"preserveOpener": @NO,
            }];
        }
        return nil;
    }

    // Main window window.open / target="_blank"
    if (EdzetIsAudienceURL(target, self.allowedOrigin)) {
        NSRect rect = NSMakeRect(120, 120, 1280, 720);
        NSWindow *audWin = [[NSWindow alloc] initWithContentRect:rect
                                                       styleMask:(NSWindowStyleMaskTitled |
                                                                  NSWindowStyleMaskClosable |
                                                                  NSWindowStyleMaskMiniaturizable |
                                                                  NSWindowStyleMaskResizable)
                                                         backing:NSBackingStoreBuffered
                                                           defer:NO];
        audWin.title = @"Edzet Audience";
        audWin.delegate = self;
        WKWebView *audWV = [[WKWebView alloc] initWithFrame:audWin.contentView.bounds configuration:configuration];
        audWV.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        audWV.navigationDelegate = self;
        audWV.UIDelegate = self;
        [audWin.contentView addSubview:audWV];
        [self.audienceWindows addObject:audWin];
        [audWin makeKeyAndOrderFront:nil];
        return audWV;
    }

    if (EdzetIsAllowedExternalURL(target) && !EdzetIsEdzetOrigin(target, self.allowedOrigin)) {
        [[NSWorkspace sharedWorkspace] openURL:target];
    }
    return nil;
}

- (void)webView:(WKWebView *)webView
runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters
initiatedByFrame:(WKFrameInfo *)frame
completionHandler:(void (^)(NSArray<NSURL *> * _Nullable URLs))completionHandler {
    (void)webView;
    (void)frame;
    NSOpenPanel *panel = [NSOpenPanel openPanel];
    panel.allowsMultipleSelection = parameters.allowsMultipleSelection;
    panel.canChooseDirectories = parameters.allowsDirectories;
    panel.canChooseFiles = !parameters.allowsDirectories || YES;
    [panel beginSheetModalForWindow:self.mainWindow completionHandler:^(NSModalResponse resp) {
        if (resp == NSModalResponseOK) {
            completionHandler(panel.URLs);
        } else {
            completionHandler(nil);
        }
    }];
}

- (void)webView:(WKWebView *)webView
runJavaScriptAlertPanelWithMessage:(NSString *)message
initiatedByFrame:(WKFrameInfo *)frame
completionHandler:(void (^)(void))completionHandler {
    (void)webView;
    (void)frame;
    NSAlert *alert = [[NSAlert alloc] init];
    alert.messageText = @"Edzet Blood";
    alert.informativeText = message ?: @"";
    [alert addButtonWithTitle:@"OK"];
    [alert beginSheetModalForWindow:self.mainWindow completionHandler:^(NSModalResponse returnCode) {
        (void)returnCode;
        completionHandler();
    }];
}

- (void)webView:(WKWebView *)webView
runJavaScriptConfirmPanelWithMessage:(NSString *)message
initiatedByFrame:(WKFrameInfo *)frame
completionHandler:(void (^)(BOOL result))completionHandler {
    (void)webView;
    (void)frame;
    NSAlert *alert = [[NSAlert alloc] init];
    alert.messageText = @"Edzet Blood";
    alert.informativeText = message ?: @"";
    [alert addButtonWithTitle:@"OK"];
    [alert addButtonWithTitle:@"Cancel"];
    [alert beginSheetModalForWindow:self.mainWindow completionHandler:^(NSModalResponse returnCode) {
        completionHandler(returnCode == NSAlertFirstButtonReturn);
    }];
}

- (void)webView:(WKWebView *)webView
runJavaScriptTextInputPanelWithPrompt:(NSString *)prompt
    defaultText:(NSString *)defaultText
initiatedByFrame:(WKFrameInfo *)frame
completionHandler:(void (^)(NSString * _Nullable result))completionHandler {
    (void)webView;
    (void)frame;
    NSAlert *alert = [[NSAlert alloc] init];
    alert.messageText = @"Edzet Blood";
    alert.informativeText = prompt ?: @"";
    [alert addButtonWithTitle:@"OK"];
    [alert addButtonWithTitle:@"Cancel"];
    NSTextField *input = [[NSTextField alloc] initWithFrame:NSMakeRect(0, 0, 300, 24)];
    input.stringValue = defaultText ?: @"";
    alert.accessoryView = input;
    [alert beginSheetModalForWindow:self.mainWindow completionHandler:^(NSModalResponse returnCode) {
        if (returnCode == NSAlertFirstButtonReturn) {
            completionHandler(input.stringValue);
        } else {
            completionHandler(nil);
        }
    }];
}

- (void)webView:(WKWebView *)webView
requestMediaCapturePermissionForOrigin:(WKSecurityOrigin *)origin
initiatedByFrame:(WKFrameInfo *)frame
           type:(WKMediaCaptureType)type
decisionHandler:(void (^)(WKPermissionDecision decision))decisionHandler API_AVAILABLE(macos(12.0)) {
    (void)frame;
    NSString *reqOrigin = origin.port > 0
        ? [NSString stringWithFormat:@"%@://%@:%ld", origin.protocol.lowercaseString, origin.host.lowercaseString, (long)origin.port]
        : [NSString stringWithFormat:@"%@://%@", origin.protocol.lowercaseString, origin.host.lowercaseString];
    if (webView == self.mainWebView &&
        [reqOrigin isEqualToString:self.allowedOrigin] &&
        type == WKMediaCaptureTypeMicrophone) {
        decisionHandler(WKPermissionDecisionGrant);
        return;
    }
    decisionHandler(WKPermissionDecisionDeny);
}

// Browser tab navigation callbacks -> emit browser.tabEvent to Go
- (void)webView:(WKWebView *)webView didStartProvisionalNavigation:(WKNavigation *)navigation {
    (void)navigation;
    EdzetBrowserTab *tab = [self.tabsByWebView objectForKey:webView];
    if (!tab) return;
    [self emitTabStatus:tab status:@"loading"];
}

- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation {
    (void)navigation;
    EdzetBrowserTab *tab = [self.tabsByWebView objectForKey:webView];
    if (!tab) return;
    NSString *u = webView.URL.absoluteString ?: @"";
    tab.lastURL = u;
    [self sendShellNotification:@"browser.tabEvent" params:@{
        @"kind": @"navigated",
        @"tabId": tab.tabId,
        @"engine": @"chromium",
        @"instanceToken": tab.instanceToken ?: @"",
        @"url": u,
        @"status": @"loading",
    }];
    [self emitTabStatus:tab status:@"loading"];
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    (void)navigation;
    EdzetBrowserTab *tab = [self.tabsByWebView objectForKey:webView];
    if (!tab) return;
    NSString *u = webView.URL.absoluteString ?: @"";
    NSString *t = webView.title ?: @"";
    tab.lastURL = u;
    tab.lastTitle = t;
    [self sendShellNotification:@"browser.tabEvent" params:@{
        @"kind": @"navigated",
        @"tabId": tab.tabId,
        @"engine": @"chromium",
        @"instanceToken": tab.instanceToken ?: @"",
        @"url": u,
        @"status": @"loaded",
    }];
    if (t.length) {
        [self sendShellNotification:@"browser.tabEvent" params:@{
            @"kind": @"title",
            @"tabId": tab.tabId,
            @"engine": @"chromium",
            @"instanceToken": tab.instanceToken ?: @"",
            @"title": t,
        }];
    }
    [self emitTabStatus:tab status:@"loaded"];
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)navigation;
    EdzetBrowserTab *tab = [self.tabsByWebView objectForKey:webView];
    if (!tab || error.code == NSURLErrorCancelled) return;
    [self sendShellNotification:@"browser.tabEvent" params:@{
        @"kind": @"error",
        @"tabId": tab.tabId,
        @"engine": @"chromium",
        @"instanceToken": tab.instanceToken ?: @"",
        @"error": error.localizedDescription ?: @"navigation failed",
    }];
}

- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)navigation;
    EdzetBrowserTab *tab = [self.tabsByWebView objectForKey:webView];
    if (!tab || error.code == NSURLErrorCancelled) return;
    [self sendShellNotification:@"browser.tabEvent" params:@{
        @"kind": @"error",
        @"tabId": tab.tabId,
        @"engine": @"chromium",
        @"instanceToken": tab.instanceToken ?: @"",
        @"error": error.localizedDescription ?: @"load failed",
    }];
}

- (void)emitTabStatus:(EdzetBrowserTab *)tab status:(NSString *)status {
    [self sendShellNotification:@"browser.tabEvent" params:@{
        @"kind": @"status",
        @"tabId": tab.tabId,
        @"engine": @"chromium",
        @"instanceToken": tab.instanceToken ?: @"",
        @"status": status ?: @"idle",
        @"canGoBack": @(tab.webView.canGoBack),
        @"canGoForward": @(tab.webView.canGoForward),
    }];
}

#pragma mark - ShellBridge WebSocket Client

- (void)connectShellBridge {
    if (self.isQuitting) return;
    NSURL *wsURL = [NSURL URLWithString:self.shellWSURLString];
    if (!wsURL) return;

    if (!self.wsSession) {
        NSURLSessionConfiguration *cfg = [NSURLSessionConfiguration ephemeralSessionConfiguration];
        self.wsSession = [NSURLSession sessionWithConfiguration:cfg
                                                       delegate:self
                                                  delegateQueue:[NSOperationQueue mainQueue]];
    }
    NSMutableURLRequest *req = [NSMutableURLRequest requestWithURL:wsURL];
    [req setValue:self.shellToken forHTTPHeaderField:@"X-Edzet-Shell-Token"];
    self.wsTask = [self.wsSession webSocketTaskWithRequest:req];
    [self.wsTask resume];
    [self receiveNextWSMessage];
}

- (void)URLSession:(NSURLSession *)session
     webSocketTask:(NSURLSessionWebSocketTask *)webSocketTask
didOpenWithProtocol:(NSString *)protocol {
    (void)session;
    (void)protocol;
    if (webSocketTask != self.wsTask) return;
    self.wsConnected = YES;
    NSArray<NSDictionary *> *queued = [self.pendingNotifications copy];
    [self.pendingNotifications removeAllObjects];
    for (NSDictionary *msg in queued) {
        [self sendWSObject:msg];
    }
}

- (void)URLSession:(NSURLSession *)session
     webSocketTask:(NSURLSessionWebSocketTask *)webSocketTask
  didCloseWithCode:(NSURLSessionWebSocketCloseCode)closeCode
            reason:(NSData *)reason {
    (void)session;
    (void)closeCode;
    (void)reason;
    if (webSocketTask == self.wsTask) {
        self.wsConnected = NO;
        [self failPendingGoRequests:@"shell bridge disconnected"];
        if (!self.isQuitting) {
            dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(500 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
                [self connectShellBridge];
            });
        }
    }
}

- (void)URLSession:(NSURLSession *)session
              task:(NSURLSessionTask *)task
didCompleteWithError:(NSError *)error {
    (void)session;
    (void)error;
    if (task == self.wsTask) {
        self.wsConnected = NO;
        [self failPendingGoRequests:@"shell bridge error"];
        if (!self.isQuitting) {
            dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(500 * NSEC_PER_MSEC)), dispatch_get_main_queue(), ^{
                [self connectShellBridge];
            });
        }
    }
}

- (void)failPendingGoRequests:(NSString *)reason {
    NSDictionary *copy = [self.pendingGoRequests copy];
    [self.pendingGoRequests removeAllObjects];
    for (NSString *key in copy) {
        void (^cb)(id, NSString *) = copy[key];
        cb(nil, reason);
    }
}

- (void)sendWSObject:(NSDictionary *)obj {
    if (!self.wsTask || !self.wsConnected) return;
    NSError *err = nil;
    NSData *data = [NSJSONSerialization dataWithJSONObject:obj options:0 error:&err];
    if (!data || err) return;
    NSString *text = [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding];
    if (!text) return;
    [self.wsTask sendMessage:[[NSURLSessionWebSocketMessage alloc] initWithString:text]
           completionHandler:^(NSError * _Nullable sendErr) {
        (void)sendErr;
    }];
}

- (void)sendShellNotification:(NSString *)method params:(id _Nullable)params {
    NSMutableDictionary *msg = [NSMutableDictionary dictionaryWithObject:method forKey:@"method"];
    if (params) msg[@"params"] = params;
    if (self.wsConnected) {
        [self sendWSObject:msg];
    } else {
        [self.pendingNotifications addObject:msg];
    }
}

- (void)callGoMethod:(NSString *)method
              params:(id _Nullable)params
          completion:(void (^)(id _Nullable result, NSString * _Nullable err))completion {
    if (!self.wsConnected) {
        if (completion) completion(nil, @"shell not connected");
        return;
    }
    self.nextShellReqID += 1;
    NSString *reqID = [NSString stringWithFormat:@"blood-%llu", (unsigned long long)self.nextShellReqID];
    if (completion) {
        self.pendingGoRequests[reqID] = [completion copy];
    }
    NSMutableDictionary *msg = [NSMutableDictionary dictionaryWithObjectsAndKeys:
                                reqID, @"id",
                                method, @"method",
                                nil];
    if (params) msg[@"params"] = params;
    [self sendWSObject:msg];

    // Safety timeout so window close / quit never hangs
    __weak typeof(self) weakSelf = self;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(3 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf) return;
        void (^cb)(id, NSString *) = strongSelf.pendingGoRequests[reqID];
        if (cb) {
            [strongSelf.pendingGoRequests removeObjectForKey:reqID];
            cb(nil, @"timeout");
        }
    });
}

- (void)sendShellResponse:(NSString *)reqID result:(id _Nullable)result errorMessage:(NSString * _Nullable)errMsg {
    if (!reqID.length) return;
    NSMutableDictionary *resp = [NSMutableDictionary dictionaryWithObject:reqID forKey:@"id"];
    if (errMsg.length) {
        resp[@"error"] = @{@"code": @"shell_error", @"message": errMsg};
    } else {
        resp[@"result"] = result ?: [NSNull null];
    }
    [self sendWSObject:resp];
}

- (void)receiveNextWSMessage {
    __weak typeof(self) weakSelf = self;
    NSURLSessionWebSocketTask *task = self.wsTask;
    if (!task) return;
    [task receiveMessageWithCompletionHandler:^(NSURLSessionWebSocketMessage * _Nullable message, NSError * _Nullable error) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (!strongSelf || task != strongSelf.wsTask) return;
        if (error) {
            return;
        }
        NSData *data = nil;
        if (message.type == NSURLSessionWebSocketMessageTypeString) {
            data = [message.string dataUsingEncoding:NSUTF8StringEncoding];
        } else {
            data = message.data;
        }
        if (data.length) {
            id parsed = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
            if ([parsed isKindOfClass:[NSDictionary class]]) {
                [strongSelf handleShellMessage:(NSDictionary *)parsed];
            }
        }
        [strongSelf receiveNextWSMessage];
    }];
}

#pragma mark - Shell RPC Method Dispatch

- (void)handleShellMessage:(NSDictionary *)msg {
    NSString *reqID = [msg[@"id"] isKindOfClass:[NSString class]] ? msg[@"id"] : nil;
    NSString *method = [msg[@"method"] isKindOfClass:[NSString class]] ? msg[@"method"] : nil;
    id params = msg[@"params"];

    // Response to a Blood -> Go request
    if (reqID.length && !method.length) {
        void (^cb)(id, NSString *) = self.pendingGoRequests[reqID];
        if (cb) {
            [self.pendingGoRequests removeObjectForKey:reqID];
            NSDictionary *errObj = [msg[@"error"] isKindOfClass:[NSDictionary class]] ? msg[@"error"] : nil;
            NSString *errMsg = errObj ? ([errObj[@"message"] isKindOfClass:[NSString class]] ? errObj[@"message"] : @"rpc error") : nil;
            cb(msg[@"result"], errMsg);
        }
        return;
    }

    if (!method.length) return;
    NSDictionary *p = [params isKindOfClass:[NSDictionary class]] ? (NSDictionary *)params : @{};

    // Notifications from Go
    if (!reqID.length) {
        if ([method isEqualToString:@"recorder.trayUpdate"]) {
            [self updateRecorderTrayWithParams:p];
        }
        return;
    }

    // Requests from Go
    if ([method isEqualToString:@"dialog.openFile"]) {
        [self handleOpenFileDialog:p reqID:reqID];
    } else if ([method isEqualToString:@"dialog.saveFile"]) {
        [self handleSaveFileDialog:p reqID:reqID];
    } else if ([method isEqualToString:@"shell.openExternal"]) {
        NSString *raw = [p[@"url"] isKindOfClass:[NSString class]] ? p[@"url"] : @"";
        NSURL *u = [NSURL URLWithString:[raw stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]]];
        if (!EdzetIsAllowedExternalURL(u)) {
            [self sendShellResponse:reqID result:nil errorMessage:@"Disallowed external URL scheme"];
            return;
        }
        [[NSWorkspace sharedWorkspace] openURL:u];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"shell.getDefaultBrowserStatus"]) {
        BOOL isDef = [self isDefaultHTTPHandler];
        [self sendShellResponse:reqID result:@{
            @"isDefault": @(isDef),
            @"supported": @YES,
            @"platform": @"darwin",
        } errorMessage:nil];
    } else if ([method isEqualToString:@"shell.setAsDefaultBrowser"]) {
        [self handleSetDefaultBrowser:reqID];
    } else if ([method isEqualToString:@"print.html"]) {
        [self handlePrintHTML:p reqID:reqID];
    } else if ([method isEqualToString:@"window.show"] || [method isEqualToString:@"window.focus"]) {
        if (self.mainWindow) {
            if (self.mainWindow.isMiniaturized) [self.mainWindow deminiaturize:nil];
            [self.mainWindow makeKeyAndOrderFront:nil];
            [NSApp activateIgnoringOtherApps:YES];
        }
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"window.hide"]) {
        [self.mainWindow orderOut:nil];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"window.setTitle"]) {
        NSString *t = [p[@"title"] isKindOfClass:[NSString class]] ? p[@"title"] : @"Edzet Blood";
        self.mainWindow.title = t;
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"window.minimize"]) {
        [self.mainWindow miniaturize:nil];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"window.maximize"]) {
        [self.mainWindow zoom:nil];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"window.fullscreen"]) {
        [self.mainWindow toggleFullScreen:nil];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"window.close"]) {
        self.allowWindowClose = YES;
        [self.mainWindow close];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"app.quit"]) {
        self.isQuitting = YES;
        self.allowWindowClose = YES;
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
        dispatch_async(dispatch_get_main_queue(), ^{
            [NSApp terminate:nil];
        });
    } else if ([method isEqualToString:@"app.relaunch"]) {
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
        NSString *bundlePath = [[NSBundle mainBundle] bundlePath];
        if (bundlePath.length) {
            NSTask *task = [[NSTask alloc] init];
            task.executableURL = [NSURL fileURLWithPath:@"/usr/bin/open"];
            task.arguments = @[@"-n", bundlePath];
            [task launchAndReturnError:nil];
        }
        self.isQuitting = YES;
        self.allowWindowClose = YES;
        dispatch_async(dispatch_get_main_queue(), ^{
            [NSApp terminate:nil];
        });
    } else if ([method isEqualToString:@"clipboard.readText"]) {
        NSString *text = [[NSPasteboard generalPasteboard] stringForType:NSPasteboardTypeString] ?: @"";
        [self sendShellResponse:reqID result:@{@"text": text} errorMessage:nil];
    } else if ([method isEqualToString:@"clipboard.writeText"]) {
        NSString *text = [p[@"text"] isKindOfClass:[NSString class]] ? p[@"text"] : @"";
        NSPasteboard *pb = [NSPasteboard generalPasteboard];
        [pb clearContents];
        [pb setString:text forType:NSPasteboardTypeString];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method hasPrefix:@"browser."]) {
        [self handleBrowserRPC:method params:p reqID:reqID];
    } else if ([method hasPrefix:@"recorder."]) {
        [self handleRecorderRPC:method params:p reqID:reqID];
    } else {
        [self sendShellResponse:reqID result:nil errorMessage:[NSString stringWithFormat:@"unknown shell method: %@", method]];
    }
}

#pragma mark - Native Dialogs, Print, Default Browser

- (void)handleOpenFileDialog:(NSDictionary *)p reqID:(NSString *)reqID {
    NSOpenPanel *panel = [NSOpenPanel openPanel];
    if ([p[@"title"] isKindOfClass:[NSString class]] && ((NSString *)p[@"title"]).length) {
        panel.title = p[@"title"];
    }
    BOOL chooseDirs = [p[@"canChooseDirectories"] boolValue];
    BOOL chooseFiles = p[@"canChooseFiles"] != nil ? [p[@"canChooseFiles"] boolValue] : !chooseDirs;
    panel.canChooseFiles = chooseFiles;
    panel.canChooseDirectories = chooseDirs;
    panel.canCreateDirectories = [p[@"canCreateDirectories"] boolValue];
    panel.allowsMultipleSelection = [p[@"allowMultiple"] boolValue] ||
                                    [p[@"allowsMultipleSelection"] boolValue] ||
                                    [p[@"multiSelections"] boolValue];
    panel.showsHiddenFiles = [p[@"showHiddenFiles"] boolValue];

    NSString *defPath = [p[@"defaultPath"] isKindOfClass:[NSString class]] ? p[@"defaultPath"] :
                        ([p[@"defaultDirectory"] isKindOfClass:[NSString class]] ? p[@"defaultDirectory"] : nil);
    if (defPath.length) {
        panel.directoryURL = [NSURL fileURLWithPath:defPath];
    }
    NSArray<UTType *> *types = EdzetContentTypesFromFilters(p[@"filters"]);
    if (types.count > 0) {
        panel.allowedContentTypes = types;
    }

    void (^done)(NSModalResponse) = ^(NSModalResponse resp) {
        if (resp != NSModalResponseOK) {
            [self sendShellResponse:reqID result:@{@"paths": @[], @"canceled": @YES} errorMessage:nil];
            return;
        }
        NSMutableArray<NSString *> *paths = [NSMutableArray array];
        for (NSURL *u in panel.URLs) {
            if (u.path.length) [paths addObject:u.path];
        }
        [self sendShellResponse:reqID result:@{@"paths": paths, @"canceled": @NO} errorMessage:nil];
    };

    if (self.mainWindow) {
        [panel beginSheetModalForWindow:self.mainWindow completionHandler:done];
    } else {
        done([panel runModal]);
    }
}

- (void)handleSaveFileDialog:(NSDictionary *)p reqID:(NSString *)reqID {
    NSSavePanel *panel = [NSSavePanel savePanel];
    if ([p[@"title"] isKindOfClass:[NSString class]] && ((NSString *)p[@"title"]).length) {
        panel.title = p[@"title"];
    }
    panel.canCreateDirectories = [p[@"canCreateDirectories"] boolValue];
    NSString *filename = [p[@"filename"] isKindOfClass:[NSString class]] ? p[@"filename"] : nil;
    NSString *defPath = [p[@"defaultPath"] isKindOfClass:[NSString class]] ? p[@"defaultPath"] : nil;
    if (defPath.length) {
        panel.directoryURL = [NSURL fileURLWithPath:[defPath stringByDeletingLastPathComponent]];
        panel.nameFieldStringValue = [defPath lastPathComponent];
    } else if (filename.length) {
        panel.nameFieldStringValue = filename;
    }
    NSArray<UTType *> *types = EdzetContentTypesFromFilters(p[@"filters"]);
    if (types.count > 0) {
        panel.allowedContentTypes = types;
    }

    void (^done)(NSModalResponse) = ^(NSModalResponse resp) {
        if (resp != NSModalResponseOK || !panel.URL.path.length) {
            [self sendShellResponse:reqID result:@{@"path": @"", @"canceled": @YES} errorMessage:nil];
            return;
        }
        [self sendShellResponse:reqID result:@{@"path": panel.URL.path, @"canceled": @NO} errorMessage:nil];
    };

    if (self.mainWindow) {
        [panel beginSheetModalForWindow:self.mainWindow completionHandler:done];
    } else {
        done([panel runModal]);
    }
}

- (BOOL)isDefaultHTTPHandler {
    NSString *myBundleID = [[NSBundle mainBundle] bundleIdentifier] ?: @"com.edzet.blood";
    NSURL *httpApp = [[NSWorkspace sharedWorkspace] URLForApplicationToOpenURL:[NSURL URLWithString:@"https://edzet.com"]];
    if (!httpApp) return NO;
    NSBundle *b = [NSBundle bundleWithURL:httpApp];
    return [b.bundleIdentifier isEqualToString:myBundleID];
}

- (void)handleSetDefaultBrowser:(NSString *)reqID {
    NSURL *appURL = [[NSBundle mainBundle] bundleURL];
    if (@available(macOS 12.0, *)) {
        if (appURL && [appURL.pathExtension isEqualToString:@"app"]) {
            [[NSWorkspace sharedWorkspace] setDefaultApplicationAtURL:appURL
                                                toOpenURLsWithScheme:@"http"
                                                          completionHandler:^(NSError * _Nullable err1) {
                (void)err1;
                [[NSWorkspace sharedWorkspace] setDefaultApplicationAtURL:appURL
                                                    toOpenURLsWithScheme:@"https"
                                                              completionHandler:^(NSError * _Nullable err2) {
                    (void)err2;
                    dispatch_async(dispatch_get_main_queue(), ^{
                        BOOL isDef = [self isDefaultHTTPHandler];
                        BOOL openedSettings = NO;
                        if (!isDef) {
                            NSURL *prefs = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.Desktop-Settings.extension"];
                            if (prefs) {
                                openedSettings = [[NSWorkspace sharedWorkspace] openURL:prefs];
                            }
                        }
                        [self sendShellResponse:reqID result:@{
                            @"isDefault": @(isDef),
                            @"openedSettings": @(openedSettings),
                        } errorMessage:nil];
                    });
                }];
            }];
            return;
        }
    }
    NSURL *prefs = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.Desktop-Settings.extension"];
    BOOL opened = prefs ? [[NSWorkspace sharedWorkspace] openURL:prefs] : NO;
    [self sendShellResponse:reqID result:@{@"isDefault": @NO, @"openedSettings": @(opened)} errorMessage:nil];
}

- (void)handlePrintHTML:(NSDictionary *)p reqID:(NSString *)reqID {
    NSString *html = [p[@"html"] isKindOfClass:[NSString class]] ? p[@"html"] : @"";
    if (!html.length) {
        [self sendShellResponse:reqID result:nil errorMessage:@"print.html requires non-empty html"];
        return;
    }
    EdzetPrintJob *job = [[EdzetPrintJob alloc] init];
    job.hostWindow = self.mainWindow;
    __weak typeof(self) weakSelf = self;
    __weak EdzetPrintJob *weakJob = job;
    job.completion = ^(BOOL ok, NSString * _Nullable errMsg) {
        __strong typeof(weakSelf) strongSelf = weakSelf;
        if (strongSelf && weakJob) {
            [strongSelf.activePrintJobs removeObject:weakJob];
        }
        if (errMsg.length) {
            [strongSelf sendShellResponse:reqID result:nil errorMessage:errMsg];
        } else {
            [strongSelf sendShellResponse:reqID result:@{@"ok": @(ok), @"canceled": @(!ok)} errorMessage:nil];
        }
    };
    [self.activePrintJobs addObject:job];
    [job startWithHTML:html];
}

#pragma mark - Embedded WKWebView Browser Tabs

- (NSRect)appKitFrameFromCSSBounds:(NSRect)cssBounds {
    CGFloat contentH = self.mainWindow.contentView.bounds.size.height;
    CGFloat y = contentH - cssBounds.origin.y - cssBounds.size.height;
    return NSMakeRect(cssBounds.origin.x, y, MAX(0.0, cssBounds.size.width), MAX(0.0, cssBounds.size.height));
}

- (void)relayoutAllBrowserTabs {
    for (EdzetBrowserTab *tab in self.browserTabs.allValues) {
        if (tab.webView) {
            tab.webView.frame = [self appKitFrameFromCSSBounds:tab.cssBounds];
        }
    }
}

- (void)closeAllBrowserTabs {
    for (EdzetBrowserTab *tab in self.browserTabs.allValues) {
        [tab.webView removeFromSuperview];
    }
    [self.browserTabs removeAllObjects];
}

- (NSRect)parseBoundsDict:(id)rawBounds {
    if (![rawBounds isKindOfClass:[NSDictionary class]]) {
        return NSMakeRect(0, 0, 0, 0);
    }
    NSDictionary *d = (NSDictionary *)rawBounds;
    return NSMakeRect([d[@"x"] doubleValue],
                      [d[@"y"] doubleValue],
                      MAX(0.0, [d[@"width"] doubleValue]),
                      MAX(0.0, [d[@"height"] doubleValue]));
}

- (void)handleBrowserRPC:(NSString *)method params:(NSDictionary *)p reqID:(NSString *)reqID {
    if ([method isEqualToString:@"browser.init"]) {
        [self sendShellResponse:reqID result:@{
            @"cdpBaseUrl": @"",
            @"chromiumVersion": @"WebKit-native",
        } errorMessage:nil];
        return;
    }
    if ([method isEqualToString:@"browser.shutdown"]) {
        [self closeAllBrowserTabs];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
        return;
    }
    if ([method isEqualToString:@"browser.clearBrowsingData"]) {
        NSSet<NSString *> *allTypes = [WKWebsiteDataStore allWebsiteDataTypes];
        [[WKWebsiteDataStore defaultDataStore] removeDataOfTypes:allTypes
                                                   modifiedSince:[NSDate distantPast]
                                               completionHandler:^{
            [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
        }];
        return;
    }

    NSString *tabId = [p[@"tabId"] isKindOfClass:[NSString class]] ? p[@"tabId"] : @"";
    if ([method isEqualToString:@"browser.openTab"]) {
        if (!tabId.length) {
            [self sendShellResponse:reqID result:nil errorMessage:@"browser.openTab requires tabId"];
            return;
        }
        EdzetBrowserTab *existing = self.browserTabs[tabId];
        if (existing) {
            [existing.webView removeFromSuperview];
            [self.browserTabs removeObjectForKey:tabId];
        }

        WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
        cfg.websiteDataStore = [WKWebsiteDataStore defaultDataStore];
        NSRect cssBounds = [self parseBoundsDict:p[@"bounds"]];
        NSRect frame = [self appKitFrameFromCSSBounds:cssBounds];
        WKWebView *wv = [[WKWebView alloc] initWithFrame:frame configuration:cfg];
        wv.navigationDelegate = self;
        wv.UIDelegate = self;
        if (@available(macOS 13.3, *)) {
            wv.inspectable = YES;
        }

        double zoom = [p[@"zoom"] isKindOfClass:[NSNumber class]] ? [p[@"zoom"] doubleValue] : 1.0;
        if (zoom > 0.25 && zoom <= 4.0) wv.pageZoom = zoom;

        BOOL visible = [p[@"visible"] boolValue];
        wv.hidden = !visible;

        EdzetBrowserTab *tab = [[EdzetBrowserTab alloc] init];
        tab.tabId = tabId;
        tab.instanceToken = [p[@"instanceToken"] isKindOfClass:[NSString class]] ? p[@"instanceToken"] : @"";
        tab.webView = wv;
        tab.cssBounds = cssBounds;
        tab.visible = visible;
        tab.zoom = zoom > 0 ? zoom : 1.0;
        tab.lastURL = [p[@"url"] isKindOfClass:[NSString class]] ? p[@"url"] : @"about:blank";
        tab.lastTitle = @"";

        self.browserTabs[tabId] = tab;
        [self.tabsByWebView setObject:tab forKey:wv];
        [self.mainWindow.contentView addSubview:wv positioned:NSWindowAbove relativeTo:self.mainWebView];

        NSString *urlStr = tab.lastURL;
        if (urlStr.length && ![urlStr isEqualToString:@"about:blank"]) {
            NSURL *u = [NSURL URLWithString:urlStr];
            if (u && !EdzetIsEdzetOrigin(u, self.allowedOrigin)) {
                [wv loadRequest:[NSURLRequest requestWithURL:u]];
            }
        }

        [self sendShellResponse:reqID result:@{
            @"id": tabId,
            @"tabId": tabId,
            @"url": tab.lastURL,
            @"title": @"",
            @"status": [tab.lastURL isEqualToString:@"about:blank"] ? @"idle" : @"loading",
            @"canGoBack": @NO,
            @"canGoForward": @NO,
            @"zoom": @(tab.zoom),
            @"muted": @NO,
            @"appearance": @"system",
            @"visible": @(visible),
            @"engine": @"chromium",
        } errorMessage:nil];
        return;
    }

    EdzetBrowserTab *tab = self.browserTabs[tabId];
    if (!tab) {
        if ([method isEqualToString:@"browser.closeTab"]) {
            [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
        } else {
            [self sendShellResponse:reqID result:nil errorMessage:@"browser tab not found"];
        }
        return;
    }

    if ([method isEqualToString:@"browser.closeTab"]) {
        [tab.webView removeFromSuperview];
        [self.browserTabs removeObjectForKey:tabId];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.navigate"]) {
        NSString *uStr = [p[@"url"] isKindOfClass:[NSString class]] ? p[@"url"] : @"";
        NSURL *u = [NSURL URLWithString:uStr];
        if (!u || EdzetIsEdzetOrigin(u, self.allowedOrigin)) {
            [self sendShellResponse:reqID result:nil errorMessage:@"invalid or blocked navigation URL"];
            return;
        }
        tab.lastURL = uStr;
        [tab.webView loadRequest:[NSURLRequest requestWithURL:u]];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.reload"]) {
        if ([p[@"ignoreCache"] boolValue]) {
            [tab.webView reloadFromOrigin];
        } else {
            [tab.webView reload];
        }
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.stop"]) {
        [tab.webView stopLoading];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.goBack"]) {
        [tab.webView goBack];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.goForward"]) {
        [tab.webView goForward];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.setZoom"]) {
        double z = [p[@"zoom"] doubleValue];
        if (z > 0.25 && z <= 4.0) {
            tab.zoom = z;
            tab.webView.pageZoom = z;
        }
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.setMuted"]) {
        tab.muted = [p[@"muted"] boolValue];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.setAppearance"]) {
        NSString *ap = [p[@"appearance"] isKindOfClass:[NSString class]] ? p[@"appearance"] : @"system";
        if ([ap isEqualToString:@"dark"]) {
            tab.webView.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
        } else if ([ap isEqualToString:@"light"]) {
            tab.webView.appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
        } else {
            tab.webView.appearance = nil;
        }
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.setViewport"]) {
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.setBounds"]) {
        tab.cssBounds = [self parseBoundsDict:p[@"bounds"]];
        tab.webView.frame = [self appKitFrameFromCSSBounds:tab.cssBounds];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.setVisible"]) {
        tab.visible = [p[@"visible"] boolValue];
        tab.webView.hidden = !tab.visible;
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.findInPage"]) {
        NSString *query = [p[@"query"] isKindOfClass:[NSString class]] ? p[@"query"] : @"";
        if (!query.length) {
            [self sendShellResponse:reqID result:@{@"count": @0, @"activeMatch": @0, @"final": @YES} errorMessage:nil];
            return;
        }
        WKFindConfiguration *fc = [[WKFindConfiguration alloc] init];
        fc.backwards = (p[@"forward"] != nil && ![p[@"forward"] boolValue]);
        fc.caseSensitive = [p[@"matchCase"] boolValue];
        fc.wraps = YES;
        [tab.webView findString:query withConfiguration:fc completionHandler:^(WKFindResult * _Nonnull result) {
            [self sendShellResponse:reqID result:@{
                @"count": result.matchFound ? @1 : @0,
                @"activeMatch": result.matchFound ? @1 : @0,
                @"final": @YES,
            } errorMessage:nil];
        }];
    } else if ([method isEqualToString:@"browser.handleDialog"] ||
               [method isEqualToString:@"browser.openDevTools"]) {
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    } else if ([method isEqualToString:@"browser.devToolsEndpoint"]) {
        [self sendShellResponse:reqID result:@{@"endpoint": @"", @"webSocketDebuggerUrl": @""} errorMessage:nil];
    } else {
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
    }
}

#pragma mark - Native macOS Screen Recorder TCC & Menu Bar Tray

- (NSString *)currentMicStatusString {
    AVAuthorizationStatus st = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
    switch (st) {
        case AVAuthorizationStatusAuthorized: return @"granted";
        case AVAuthorizationStatusDenied:
        case AVAuthorizationStatusRestricted: return @"denied";
        case AVAuthorizationStatusNotDetermined: return @"not_determined";
    }
    return @"unknown";
}

- (void)handleRecorderRPC:(NSString *)method params:(NSDictionary *)p reqID:(NSString *)reqID {
    if ([method isEqualToString:@"recorder.checkPermissions"]) {
        BOOL screenOK = CGPreflightScreenCaptureAccess();
        [self sendShellResponse:reqID result:@{
            @"screen": screenOK ? @"granted" : @"denied",
            @"microphone": [self currentMicStatusString],
            @"platform": @"darwin",
        } errorMessage:nil];
        return;
    }
    if ([method isEqualToString:@"recorder.requestPermissions"]) {
        BOOL wantScreen = (p[@"screen"] == nil && p[@"microphone"] == nil) ? YES : [p[@"screen"] boolValue];
        BOOL wantMic = [p[@"microphone"] boolValue];
        if (wantScreen && !CGPreflightScreenCaptureAccess()) {
            CGRequestScreenCaptureAccess();
        }
        void (^finish)(void) = ^{
            BOOL screenOK = CGPreflightScreenCaptureAccess();
            BOOL needsRelaunch = wantScreen && !screenOK;
            NSMutableDictionary *res = [NSMutableDictionary dictionaryWithObjectsAndKeys:
                                        screenOK ? @"granted" : @"denied", @"screen",
                                        [self currentMicStatusString], @"microphone",
                                        @"darwin", @"platform",
                                        nil];
            if (needsRelaunch) {
                res[@"needsRelaunch"] = @YES;
                res[@"hint"] = @"Turn on Screen Recording for Edzet Blood in System Settings → Privacy & Security → Screen & System Audio Recording, then quit and relaunch Edzet Blood.";
            }
            [self sendShellResponse:reqID result:res errorMessage:nil];
        };
        if (wantMic && [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio] == AVAuthorizationStatusNotDetermined) {
            [AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL granted) {
                (void)granted;
                dispatch_async(dispatch_get_main_queue(), finish);
            }];
            return;
        }
        finish();
        return;
    }
    if ([method isEqualToString:@"recorder.openScreenSettings"]) {
        NSString *pane = [p[@"pane"] isKindOfClass:[NSString class]] ? ((NSString *)p[@"pane"]).lowercaseString : @"screen";
        NSString *urlStr = ([pane isEqualToString:@"microphone"] || [pane isEqualToString:@"mic"])
            ? @"x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone"
            : @"x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture";
        NSURL *u = [NSURL URLWithString:urlStr];
        if (u) [[NSWorkspace sharedWorkspace] openURL:u];
        [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
        return;
    }
    if ([method isEqualToString:@"recorder.getTargetWindow"]) {
        NSInteger winNum = self.mainWindow ? self.mainWindow.windowNumber : 0;
        CGFloat scale = self.mainWindow ? self.mainWindow.backingScaleFactor : 2.0;
        [self sendShellResponse:reqID result:@{
            @"windowId": @(winNum > 0 ? winNum : 0),
            @"pid": @(getpid()),
            @"scaleFactor": @(scale > 0 ? scale : 2.0),
        } errorMessage:nil];
        return;
    }
    [self sendShellResponse:reqID result:@{@"ok": @YES} errorMessage:nil];
}

- (void)removeRecorderTray {
    if (self.recorderStatusItem) {
        [[NSStatusBar systemStatusBar] removeStatusItem:self.recorderStatusItem];
        self.recorderStatusItem = nil;
    }
    self.recorderStatus = @"idle";
}

- (void)updateRecorderTrayWithParams:(NSDictionary *)p {
    NSString *status = [p[@"status"] isKindOfClass:[NSString class]] ? p[@"status"] : @"idle";
    if ([status isEqualToString:@"idle"]) {
        [self removeRecorderTray];
        return;
    }
    self.recorderStatus = status;
    if (!self.recorderStatusItem) {
        self.recorderStatusItem = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
    }
    NSInteger elapsedSec = ([p[@"elapsedMs"] longLongValue]) / 1000;
    NSString *label = [status isEqualToString:@"paused"]
        ? [NSString stringWithFormat:@"⏸ %02ld:%02ld", (long)(elapsedSec / 60), (long)(elapsedSec % 60)]
        : [NSString stringWithFormat:@"● %02ld:%02ld", (long)(elapsedSec / 60), (long)(elapsedSec % 60)];
    self.recorderStatusItem.button.title = label;

    NSMenu *menu = [[NSMenu alloc] init];
    if ([status isEqualToString:@"paused"]) {
        NSMenuItem *item = [menu addItemWithTitle:@"Resume Recording" action:@selector(trayResume:) keyEquivalent:@""];
        item.target = self;
    } else {
        NSMenuItem *item = [menu addItemWithTitle:@"Pause Recording" action:@selector(trayPause:) keyEquivalent:@""];
        item.target = self;
    }
    NSMenuItem *mark = [menu addItemWithTitle:@"Add Highlight Marker" action:@selector(trayMarker:) keyEquivalent:@""];
    mark.target = self;
    [menu addItem:[NSMenuItem separatorItem]];
    NSMenuItem *stop = [menu addItemWithTitle:@"Stop Recording" action:@selector(trayStop:) keyEquivalent:@""];
    stop.target = self;
    NSMenuItem *cancel = [menu addItemWithTitle:@"Cancel Recording" action:@selector(trayCancel:) keyEquivalent:@""];
    cancel.target = self;
    self.recorderStatusItem.menu = menu;
}

- (void)trayPause:(id)sender { (void)sender; [self sendShellNotification:@"recorder.trayAction" params:@{@"action": @"pause"}]; }
- (void)trayResume:(id)sender { (void)sender; [self sendShellNotification:@"recorder.trayAction" params:@{@"action": @"resume"}]; }
- (void)trayMarker:(id)sender { (void)sender; [self sendShellNotification:@"recorder.trayAction" params:@{@"action": @"marker"}]; }
- (void)trayStop:(id)sender { (void)sender; [self sendShellNotification:@"recorder.trayAction" params:@{@"action": @"stop"}]; }
- (void)trayCancel:(id)sender { (void)sender; [self sendShellNotification:@"recorder.trayAction" params:@{@"action": @"cancel"}]; }

@end

// ============================================================================
// Entry point called from Blood main.blood
// ============================================================================

int32_t blood_shell_run(
    const char *url_cstr,
    const char *shell_ws_cstr,
    const char *shell_token_cstr,
    int32_t core_pid
) {
    @autoreleasepool {
        if (!url_cstr || !shell_ws_cstr || !shell_token_cstr) {
            return 1;
        }
        NSApplication *app = [NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyRegular];

        EdzetBloodAppDelegate *delegate = [[EdzetBloodAppDelegate alloc]
            initWithURL:[NSString stringWithUTF8String:url_cstr]
                shellWS:[NSString stringWithUTF8String:shell_ws_cstr]
             shellToken:[NSString stringWithUTF8String:shell_token_cstr]
                corePID:(pid_t)core_pid];
        [app setDelegate:delegate];
        [app run];
        return 0;
    }
}
