#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>

// Status codes shared with pdf_darwin.go.
enum {
    EdzetPrintOK = 0,
    EdzetPrintCancelled = 1,
    EdzetPrintBusy = 2,
    EdzetPrintLoadFailed = 3,
    EdzetPrintNoOperation = 4,
    EdzetPrintSaveFailed = 5,
    EdzetPrintException = 6,
    EdzetPrintWebContentGone = 7,
    EdzetPrintWrongThread = 8,
    EdzetPrintNoWindow = 9,
};

static NSPrintInfo *edzetPrintInfo(void) {
    NSPrintInfo *info = [[NSPrintInfo sharedPrintInfo] copy];
    info.paperSize = NSMakeSize(595.28, 841.89);
    info.topMargin = 45;
    info.bottomMargin = 45;
    info.leftMargin = 45;
    info.rightMargin = 45;
    info.horizontallyCentered = NO;
    info.verticallyCentered = NO;
    info.horizontalPagination = NSPrintingPaginationModeAutomatic;
    info.verticalPagination = NSPrintingPaginationModeAutomatic;
    return info;
}

static WKWebView *edzetDocumentView(id<WKNavigationDelegate> delegate, NSWindow **hostOut) {
    WKWebViewConfiguration *configuration = [[WKWebViewConfiguration alloc] init];
    configuration.defaultWebpagePreferences.allowsContentJavaScript = NO;
    configuration.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
    WKWebView *view = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 700, 950) configuration:configuration];
    // WebKit paginates only views that live in a window. This one is never shown.
    NSWindow *host = [[NSWindow alloc] initWithContentRect:view.frame styleMask:NSWindowStyleMaskBorderless
                                                   backing:NSBackingStoreBuffered defer:NO];
    host.releasedWhenClosed = NO;
    host.contentView = view;
    view.navigationDelegate = delegate;
    *hostOut = host;
    return view;
}

// ---------------------------------------------------------------------------
// PDF: runs only in the `--edzet-webkit-pdf` helper process, synchronously on
// its main thread before any run loop or dispatch queue is serving it. A
// WebKit fault there ends the helper, never the app.

@interface EdzetPDFNavigation : NSObject <WKNavigationDelegate>
@property BOOL finished;
@property BOOL failed;
@property BOOL printFinished;
@property BOOL printSucceeded;
@end

@implementation EdzetPDFNavigation
- (void)printOperationDidRun:(NSPrintOperation *)operation success:(BOOL)success contextInfo:(void *)contextInfo {
    self.printSucceeded = success;
    self.printFinished = YES;
}
- (void)webView:(WKWebView *)view didFinishNavigation:(WKNavigation *)navigation {
    self.finished = YES;
}
- (void)webView:(WKWebView *)view didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    self.failed = YES;
    self.finished = YES;
}
- (void)webView:(WKWebView *)view didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    self.failed = YES;
    self.finished = YES;
}
- (void)webViewWebContentProcessDidTerminate:(WKWebView *)view {
    self.failed = YES;
    self.finished = YES;
    self.printFinished = YES;
}
@end

static int edzetRenderPDF(const char *html, const char *destination) {
    // Spinning the run loop inside a main-queue block starves WebKit's IPC, so
    // this path refuses anything but the helper's bare main thread.
    if (![NSThread isMainThread] || destination == NULL) return EdzetPrintWrongThread;
    @autoreleasepool {
        @try {
            [NSApplication sharedApplication];
            EdzetPDFNavigation *navigation = [[EdzetPDFNavigation alloc] init];
            NSWindow *host = nil;
            WKWebView *view = edzetDocumentView(navigation, &host);
            [view loadHTMLString:[NSString stringWithUTF8String:html] baseURL:nil];
            NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:15];
            while (!navigation.finished && [deadline timeIntervalSinceNow] > 0) {
                [[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode
                                         beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.02]];
            }
            if (!navigation.finished || navigation.failed) return EdzetPrintLoadFailed;

            NSPrintInfo *info = edzetPrintInfo();
            info.jobDisposition = NSPrintSaveJob;
            info.dictionary[NSPrintJobSavingURL] = [NSURL fileURLWithPath:[NSString stringWithUTF8String:destination]];
            NSPrintOperation *operation = [view printOperationWithPrintInfo:info];
            if (!operation) return EdzetPrintNoOperation;
            operation.view.frame = view.bounds;
            operation.showsPrintPanel = NO;
            operation.showsProgressPanel = NO;
            [operation runOperationModalForWindow:host delegate:navigation
                                   didRunSelector:@selector(printOperationDidRun:success:contextInfo:) contextInfo:NULL];
            deadline = [NSDate dateWithTimeIntervalSinceNow:30];
            while (!navigation.printFinished && [deadline timeIntervalSinceNow] > 0) {
                [[NSRunLoop currentRunLoop] runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.02]];
            }
            return navigation.printFinished && navigation.printSucceeded ? EdzetPrintOK : EdzetPrintSaveFailed;
        } @catch (NSException *exception) {
            return EdzetPrintException;
        }
    }
}

// ---------------------------------------------------------------------------
// Print: runs inside the app. Every step is an ordinary main-queue callback,
// so the app's own run loop keeps serving WebKit, the print sheet's events
// and Wails while the panel is open. Only the calling goroutine waits.

@class EdzetPrintJob;
static EdzetPrintJob *edzetActivePrint; // main thread only

@interface EdzetPrintJob : NSObject <WKNavigationDelegate>
@property(strong) WKWebView *view;
@property(strong) NSWindow *host;
@property(strong) dispatch_semaphore_t done;
@property int status;
@property BOOL printing;
@property BOOL settled;
- (void)finish:(int)status;
@end

@implementation EdzetPrintJob
- (void)finish:(int)status {
    if (self.settled) return;
    self.settled = YES;
    self.status = status;
    self.view.navigationDelegate = nil;
    // Release the WebKit objects on a later turn, never inside their own callbacks.
    dispatch_async(dispatch_get_main_queue(), ^{
        @try { [self.view stopLoading]; } @catch (NSException *exception) {}
        self.view = nil;
        self.host = nil;
        if (edzetActivePrint == self) edzetActivePrint = nil;
    });
    dispatch_semaphore_signal(self.done);
}
- (void)webView:(WKWebView *)view didFinishNavigation:(WKNavigation *)navigation {
    if (self.settled || self.printing) return;
    self.printing = YES;
    @try {
        NSWindow *parent = NSApp.keyWindow ?: NSApp.mainWindow;
        if (parent == nil || !parent.visible || parent.attachedSheet != nil) {
            [self finish:EdzetPrintNoWindow];
            return;
        }
        NSPrintOperation *operation = [view printOperationWithPrintInfo:edzetPrintInfo()];
        if (!operation) {
            [self finish:EdzetPrintNoOperation];
            return;
        }
        operation.view.frame = view.bounds;
        operation.showsPrintPanel = YES;
        operation.showsProgressPanel = YES;
        // A sheet returns immediately; the app's run loop drives it.
        [operation runOperationModalForWindow:parent delegate:self
                               didRunSelector:@selector(printOperationDidRun:success:contextInfo:) contextInfo:NULL];
    } @catch (NSException *exception) {
        [self finish:EdzetPrintException];
    }
}
- (void)printOperationDidRun:(NSPrintOperation *)operation success:(BOOL)success contextInfo:(void *)contextInfo {
    [self finish:success ? EdzetPrintOK : EdzetPrintCancelled];
}
- (void)webView:(WKWebView *)view didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    if (!self.printing) [self finish:EdzetPrintLoadFailed];
}
- (void)webView:(WKWebView *)view didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    if (!self.printing) [self finish:EdzetPrintLoadFailed];
}
- (void)webViewWebContentProcessDidTerminate:(WKWebView *)view {
    // Before the panel opens this is a load failure. Once it is open, the
    // print operation reports its own outcome and the sheet must close first.
    if (!self.printing) [self finish:EdzetPrintWebContentGone];
}
@end

// edzetPrintDocument shows the native print sheet for prepared markup and
// blocks the calling (non-main) thread until the sheet is done.
static int edzetPrintDocument(const char *html) {
    // Blocking the main thread would freeze the app it is meant to serve.
    if ([NSThread isMainThread] || NSApp == nil) return EdzetPrintWrongThread;
    NSString *markup = [NSString stringWithUTF8String:html];
    if (markup == nil) return EdzetPrintLoadFailed;
    EdzetPrintJob *job = [[EdzetPrintJob alloc] init];
    job.done = dispatch_semaphore_create(0);
    dispatch_async(dispatch_get_main_queue(), ^{
        if (edzetActivePrint != nil) {
            job.status = EdzetPrintBusy;
            job.settled = YES;
            dispatch_semaphore_signal(job.done);
            return;
        }
        edzetActivePrint = job;
        @try {
            NSWindow *host = nil;
            job.view = edzetDocumentView(job, &host);
            job.host = host;
            [job.view loadHTMLString:markup baseURL:nil];
        } @catch (NSException *exception) {
            [job finish:EdzetPrintException];
            return;
        }
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 20 * NSEC_PER_SEC), dispatch_get_main_queue(), ^{
            if (!job.printing) [job finish:EdzetPrintLoadFailed];
        });
    });
    dispatch_semaphore_wait(job.done, DISPATCH_TIME_FOREVER);
    return job.status;
}
