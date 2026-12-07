#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>

@interface FusedocsPrintNavigation : NSObject <WKNavigationDelegate>
@property BOOL finished;
@property BOOL failed;
@property BOOL printFinished;
@property BOOL printSucceeded;
@end

@implementation FusedocsPrintNavigation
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
@end

static int renderOnMainThread(const char *html, const char *destination) {
    @autoreleasepool {
        static BOOL active = NO;
        if (active) return 2;
        active = YES;
        @try {
            [NSApplication sharedApplication];
            WKWebViewConfiguration *configuration = [[WKWebViewConfiguration alloc] init];
            configuration.defaultWebpagePreferences.allowsContentJavaScript = NO;
            configuration.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
            WKWebView *view = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 700, 950)
                                                 configuration:configuration];
            FusedocsPrintNavigation *navigation = [[FusedocsPrintNavigation alloc] init];
            NSWindow *activeWindow = NSApp.keyWindow ?: NSApp.mainWindow;
            NSWindow *host = [[NSWindow alloc] initWithContentRect:view.frame styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
            host.contentView = view;
            view.navigationDelegate = navigation;
            [view loadHTMLString:[NSString stringWithUTF8String:html] baseURL:nil];
            NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:15];
            while (!navigation.finished && [deadline timeIntervalSinceNow] > 0) {
                [[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode
                                         beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.02]];
            }
            if (!navigation.finished || navigation.failed) return 3;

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
            if (destination != NULL) {
                info.jobDisposition = NSPrintSaveJob;
                info.dictionary[NSPrintJobSavingURL] = [NSURL fileURLWithPath:[NSString stringWithUTF8String:destination]];
            }
            NSPrintOperation *operation = [view printOperationWithPrintInfo:info];
            if (!operation) return 4;
            operation.view.frame = view.bounds;
            operation.showsPrintPanel = destination == NULL;
            operation.showsProgressPanel = destination == NULL;
            NSWindow *parent = destination == NULL && activeWindow ? activeWindow : host;
            [operation runOperationModalForWindow:parent delegate:navigation didRunSelector:@selector(printOperationDidRun:success:contextInfo:) contextInfo:NULL];
            while (!navigation.printFinished) {
                [[NSRunLoop currentRunLoop] runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.02]];
            }
            return navigation.printSucceeded ? 0 : (destination == NULL ? 1 : 5);
        } @catch (NSException *exception) {
            return 6;
        } @finally {
            active = NO;
        }
    }
}

static int fusedocsRenderDocument(const char *html, const char *destination) {
    if ([NSThread isMainThread]) return renderOnMainThread(html, destination);
    __block int result;
    dispatch_sync(dispatch_get_main_queue(), ^{
        result = renderOnMainThread(html, destination);
    });
    return result;
}
