#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>
#include <stdio.h>
#include <unistd.h>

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

static inline void edzetWakeRunLoop(void) {
    CFRunLoopStop(CFRunLoopGetMain());
}

static BOOL edzetSpin(BOOL *flag, NSTimeInterval seconds) {
    CFAbsoluteTime deadline = CFAbsoluteTimeGetCurrent() + seconds;
    while (!*flag) {
        CFTimeInterval remaining = deadline - CFAbsoluteTimeGetCurrent();
        if (remaining <= 0) break;
        CFTimeInterval slice = remaining < 0.25 ? remaining : 0.25;
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, slice, false);
    }
    return *flag;
}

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
    edzetWakeRunLoop();
}
- (void)webView:(WKWebView *)view didFinishNavigation:(WKNavigation *)navigation {
    self.finished = YES;
    edzetWakeRunLoop();
}
- (void)webView:(WKWebView *)view didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    self.failed = YES;
    self.finished = YES;
    edzetWakeRunLoop();
}
- (void)webView:(WKWebView *)view didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    self.failed = YES;
    self.finished = YES;
    edzetWakeRunLoop();
}
- (void)webViewWebContentProcessDidTerminate:(WKWebView *)view {
    self.failed = YES;
    self.finished = YES;
    self.printFinished = YES;
    edzetWakeRunLoop();
}
@end

static int edzetRenderPDF(const char *html, const char *destination) {
    // Spinning the run loop inside a main-queue block starves WebKit's IPC, so
    // this path refuses anything but the helper's bare main thread.
    if (![NSThread isMainThread] || destination == NULL) return EdzetPrintWrongThread;
    @autoreleasepool {
        WKWebView *view = nil;
        NSWindow *host = nil;
        @try {
            [NSApplication sharedApplication];
            EdzetPDFNavigation *navigation = [[EdzetPDFNavigation alloc] init];
            view = edzetDocumentView(navigation, &host);
            [view loadHTMLString:[NSString stringWithUTF8String:html] baseURL:nil];
            CFAbsoluteTime deadline = CFAbsoluteTimeGetCurrent() + 15.0;
            while (!navigation.finished) {
                CFTimeInterval remaining = deadline - CFAbsoluteTimeGetCurrent();
                if (remaining <= 0) break;
                CFTimeInterval slice = remaining < 0.25 ? remaining : 0.25;
                CFRunLoopRunInMode(kCFRunLoopDefaultMode, slice, false);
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
            deadline = CFAbsoluteTimeGetCurrent() + 30.0;
            while (!navigation.printFinished) {
                CFTimeInterval remaining = deadline - CFAbsoluteTimeGetCurrent();
                if (remaining <= 0) break;
                CFTimeInterval slice = remaining < 0.25 ? remaining : 0.25;
                CFRunLoopRunInMode(kCFRunLoopDefaultMode, slice, false);
            }
            return navigation.printFinished && navigation.printSucceeded ? EdzetPrintOK : EdzetPrintSaveFailed;
        } @catch (NSException *exception) {
            return EdzetPrintException;
        } @finally {
            view.navigationDelegate = nil;
            [view stopLoading];
            [host close];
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

// ---------------------------------------------------------------------------
// Paged PDF: the rich engine. Content JavaScript stays off; the paginator is
// injected by the app with callAsyncJavaScript, each page is captured with
// createPDFWithConfiguration over a ceil'd rect, and the pages are redrawn
// into one CGPDFContext at 0.75 scale (CSS px to PDF points) with the link
// annotations WebKit's per-rect capture drops added back.

static NSDictionary<NSNumber *, NSArray *> *edzetBucketByPage(NSArray *items) {
    if (items.count == 0) return @{};
    NSMutableDictionary<NSNumber *, NSMutableArray *> *buckets = [NSMutableDictionary dictionary];
    for (id item in items) {
        if (![item isKindOfClass:[NSDictionary class]]) continue;
        NSInteger p = [((NSDictionary *)item)[@"page"] integerValue];
        if (p < 1) continue;
        NSNumber *key = @(p);
        NSMutableArray *list = buckets[key];
        if (!list) {
            list = [NSMutableArray array];
            buckets[key] = list;
        }
        [list addObject:item];
    }
    return buckets;
}

static void edzetDrawCapturedPage(CGContextRef pdf, CGRect media, CGFloat scale, NSData *pageData, NSInteger pageIndex, NSArray *anchors, NSArray *links) {
    CGDataProviderRef provider = CGDataProviderCreateWithCFData((__bridge CFDataRef)pageData);
    CGPDFDocumentRef single = CGPDFDocumentCreateWithProvider(provider);
    CGDataProviderRelease(provider);
    CGPDFPageRef page = single ? CGPDFDocumentGetPage(single, 1) : NULL;
    CGContextBeginPage(pdf, &media);
    if (page != NULL) {
        CGRect box = CGPDFPageGetBoxRect(page, kCGPDFMediaBox);
        CGContextSaveGState(pdf);
        // Align the captured page's top edge with the PDF page's top edge.
        CGContextTranslateCTM(pdf, 0, media.size.height - box.size.height * scale);
        CGContextScaleCTM(pdf, scale, scale);
        CGContextTranslateCTM(pdf, -box.origin.x, -box.origin.y);
        CGContextDrawPDFPage(pdf, page);
        CGContextRestoreGState(pdf);
    }
    for (NSDictionary *anchor in anchors) {
        if (![anchor isKindOfClass:[NSDictionary class]] || [anchor[@"page"] integerValue] != pageIndex + 1) continue;
        NSString *name = anchor[@"id"];
        if (![name isKindOfClass:[NSString class]]) continue;
        CGPoint point = CGPointMake([anchor[@"x"] doubleValue] * scale, media.size.height - [anchor[@"y"] doubleValue] * scale);
        CGPDFContextAddDestinationAtPoint(pdf, (__bridge CFStringRef)name, point);
    }
    for (NSDictionary *link in links) {
        if (![link isKindOfClass:[NSDictionary class]] || [link[@"page"] integerValue] != pageIndex + 1) continue;
        NSString *href = link[@"href"];
        if (![href isKindOfClass:[NSString class]] || href.length == 0) continue;
        CGFloat x = [link[@"x"] doubleValue], y = [link[@"y"] doubleValue];
        CGFloat w = [link[@"width"] doubleValue], h = [link[@"height"] doubleValue];
        CGRect rect = CGRectMake(x * scale, media.size.height - (y + h) * scale, w * scale, h * scale);
        if ([href hasPrefix:@"#"]) {
            CGPDFContextSetDestinationForRect(pdf, (__bridge CFStringRef)[href substringFromIndex:1], rect);
        } else {
            NSURL *target = [NSURL URLWithString:href];
            NSString *scheme = target.scheme.lowercaseString;
            if ([scheme isEqualToString:@"http"] || [scheme isEqualToString:@"https"] || [scheme isEqualToString:@"mailto"]) {
                CGPDFContextSetURLForRect(pdf, (__bridge CFURLRef)target, rect);
            }
        }
    }
    CGContextEndPage(pdf);
    if (single) CGPDFDocumentRelease(single);
}

static int edzetPaginateAndPrepare(const char *html, const char *script, WKWebView **viewOut, NSWindow **hostOut, NSDictionary **layoutOut) {
    [NSApplication sharedApplication];
    EdzetPDFNavigation *navigation = [[EdzetPDFNavigation alloc] init];
    NSWindow *host = nil;
    WKWebView *view = edzetDocumentView(navigation, &host);
    *viewOut = view;
    *hostOut = host;
    [view loadHTMLString:[NSString stringWithUTF8String:html] baseURL:nil];
    CFAbsoluteTime deadline = CFAbsoluteTimeGetCurrent() + 15.0;
    while (!navigation.finished) {
        CFTimeInterval remaining = deadline - CFAbsoluteTimeGetCurrent();
        if (remaining <= 0) break;
        CFTimeInterval slice = remaining < 0.25 ? remaining : 0.25;
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, slice, false);
    }
    if (!navigation.finished || navigation.failed) return EdzetPrintLoadFailed;

    NSString *body = [NSString stringWithFormat:@"%@\nconst root = document.querySelector('.ez-doc') || document.body;\nconst result = await window.edzetPaginate(root);\nreturn JSON.stringify(result);",
                      [NSString stringWithUTF8String:script]];
    __block BOOL done = NO;
    __block NSString *json = nil;
    [view callAsyncJavaScript:body arguments:@{} inFrame:nil inContentWorld:WKContentWorld.defaultClientWorld
            completionHandler:^(id value, NSError *error) {
        if (error == nil && [value isKindOfClass:[NSString class]]) json = value;
        done = YES;
        edzetWakeRunLoop();
    }];
    if (!edzetSpin(&done, 60) || json == nil) return EdzetPrintLoadFailed;
    NSDictionary *layout = [NSJSONSerialization JSONObjectWithData:[json dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
    if (![layout isKindOfClass:[NSDictionary class]]) return EdzetPrintLoadFailed;
    NSInteger pages = [layout[@"pages"] integerValue];
    CGFloat width = [layout[@"width"] doubleValue];
    CGFloat height = [layout[@"height"] doubleValue];
    if (pages < 1 || pages > 2000 || width < 1 || height < 1) return EdzetPrintLoadFailed;
    CGFloat cw = ceil(width), ch = ceil(height);
    // Lay out every page in the (never shown) view before capturing.
    NSRect frame = NSMakeRect(0, 0, cw, ch * pages);
    [host setContentSize:frame.size];
    view.frame = frame;
    __block BOOL settled = NO;
    [view evaluateJavaScript:@"document.body.offsetHeight" completionHandler:^(id v, NSError *e) {
        settled = YES;
        edzetWakeRunLoop();
    }];
    edzetSpin(&settled, 10);
    *layoutOut = layout;
    return EdzetPrintOK;
}

static int edzetRenderPagedPDF(const char *html, const char *script, const char *destination) {
    if (![NSThread isMainThread] || destination == NULL || script == NULL) return EdzetPrintWrongThread;
    @autoreleasepool {
        WKWebView *view = nil;
        NSWindow *host = nil;
        @try {
            NSDictionary *layout = nil;
            int prep = edzetPaginateAndPrepare(html, script, &view, &host, &layout);
            if (prep != EdzetPrintOK) return prep;

            NSInteger pages = [layout[@"pages"] integerValue];
            CGFloat width = [layout[@"width"] doubleValue];
            CGFloat height = [layout[@"height"] doubleValue];
            CGFloat cw = ceil(width), ch = ceil(height);
            CGFloat scale = 0.75;
            CGRect media = CGRectMake(0, 0, width * scale, height * scale);
            NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:destination]];
            CGContextRef pdf = CGPDFContextCreateWithURL((__bridge CFURLRef)url, &media, NULL);
            if (pdf == NULL) return EdzetPrintSaveFailed;
            NSArray *links = [layout[@"links"] isKindOfClass:[NSArray class]] ? layout[@"links"] : @[];
            NSArray *anchors = [layout[@"anchors"] isKindOfClass:[NSArray class]] ? layout[@"anchors"] : @[];
            NSDictionary<NSNumber *, NSArray *> *anchorsByPage = edzetBucketByPage(anchors);
            NSDictionary<NSNumber *, NSArray *> *linksByPage = edzetBucketByPage(links);
            int status = EdzetPrintOK;
            for (NSInteger i = 0; i < pages && status == EdzetPrintOK; i++) {
                WKPDFConfiguration *config = [[WKPDFConfiguration alloc] init];
                config.rect = CGRectMake(0, floor(height * i), cw, ch);
                __block NSData *pageData = nil;
                __block BOOL captured = NO;
                [view createPDFWithConfiguration:config completionHandler:^(NSData *data, NSError *error) {
                    pageData = data;
                    captured = YES;
                    edzetWakeRunLoop();
                }];
                if (!edzetSpin(&captured, 30) || pageData == nil) { status = EdzetPrintSaveFailed; break; }
                NSNumber *pageKey = @(i + 1);
                edzetDrawCapturedPage(pdf, media, scale, pageData, i, anchorsByPage[pageKey], linksByPage[pageKey]);
            }
            CGPDFContextClose(pdf);
            CGContextRelease(pdf);
            return status;
        } @catch (NSException *exception) {
            return EdzetPrintException;
        } @finally {
            view.navigationDelegate = nil;
            [view stopLoading];
            [host close];
        }
    }
}

static int edzetEmitLine(int fd, const char *line) {
    size_t len = strlen(line);
    size_t off = 0;
    while (off < len) {
        ssize_t n = write(fd, line + off, len - off);
        if (n <= 0) return -1;
        off += (size_t)n;
    }
    return 0;
}

// Progressive export: paginates once, emits metadata immediately to outFD,
// then writes page-0.pdf .. page-(N-1).pdf into dirPath and emits one JSON
// line per page as soon as each page finishes.
static int edzetRenderProgressivePDF(const char *html, const char *script, const char *dirPath, int outFD) {
    if (![NSThread isMainThread] || dirPath == NULL || script == NULL) return EdzetPrintWrongThread;
    @autoreleasepool {
        WKWebView *view = nil;
        NSWindow *host = nil;
        @try {
            NSDictionary *layout = nil;
            int prep = edzetPaginateAndPrepare(html, script, &view, &host, &layout);
            if (prep != EdzetPrintOK) return prep;

            NSInteger pages = [layout[@"pages"] integerValue];
            CGFloat width = [layout[@"width"] doubleValue];
            CGFloat height = [layout[@"height"] doubleValue];
            CGFloat cw = ceil(width), ch = ceil(height);
            CGFloat scale = 0.75;
            double wPt = width * scale, hPt = height * scale;
            CGRect media = CGRectMake(0, 0, wPt, hPt);

            char metaLine[256];
            snprintf(metaLine, sizeof(metaLine), "{\"type\":\"meta\",\"pageCount\":%ld,\"width\":%.2f,\"height\":%.2f}\n",
                     (long)pages, wPt, hPt);
            if (edzetEmitLine(outFD, metaLine) != 0) return EdzetPrintCancelled;

            NSString *dir = [NSString stringWithUTF8String:dirPath];
            NSArray *links = [layout[@"links"] isKindOfClass:[NSArray class]] ? layout[@"links"] : @[];
            NSArray *anchors = [layout[@"anchors"] isKindOfClass:[NSArray class]] ? layout[@"anchors"] : @[];
            NSDictionary<NSNumber *, NSArray *> *anchorsByPage = edzetBucketByPage(anchors);
            NSDictionary<NSNumber *, NSArray *> *linksByPage = edzetBucketByPage(links);
            int status = EdzetPrintOK;
            for (NSInteger i = 0; i < pages && status == EdzetPrintOK; i++) {
                WKPDFConfiguration *config = [[WKPDFConfiguration alloc] init];
                config.rect = CGRectMake(0, floor(height * i), cw, ch);
                __block NSData *pageData = nil;
                __block BOOL captured = NO;
                [view createPDFWithConfiguration:config completionHandler:^(NSData *data, NSError *error) {
                    pageData = data;
                    captured = YES;
                    edzetWakeRunLoop();
                }];
                if (!edzetSpin(&captured, 30) || pageData == nil) { status = EdzetPrintSaveFailed; break; }

                NSString *pagePath = [dir stringByAppendingPathComponent:[NSString stringWithFormat:@"page-%ld.pdf", (long)i]];
                NSURL *url = [NSURL fileURLWithPath:pagePath];
                CGContextRef pdf = CGPDFContextCreateWithURL((__bridge CFURLRef)url, &media, NULL);
                if (pdf == NULL) { status = EdzetPrintSaveFailed; break; }
                NSNumber *pageKey = @(i + 1);
                edzetDrawCapturedPage(pdf, media, scale, pageData, i, anchorsByPage[pageKey], linksByPage[pageKey]);
                CGPDFContextClose(pdf);
                CGContextRelease(pdf);

                char pageLine[256];
                snprintf(pageLine, sizeof(pageLine), "{\"type\":\"page\",\"index\":%ld,\"width\":%.2f,\"height\":%.2f}\n",
                         (long)i, wPt, hPt);
                if (edzetEmitLine(outFD, pageLine) != 0) { status = EdzetPrintCancelled; break; }
            }
            return status;
        } @catch (NSException *exception) {
            return EdzetPrintException;
        } @finally {
            view.navigationDelegate = nil;
            [view stopLoading];
            [host close];
        }
    }
}
