//go:build darwin && cgo

#import "engine_darwin.h"

#import <Foundation/Foundation.h>
#import <AppKit/AppKit.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <CoreGraphics/CoreGraphics.h>
#import <CoreText/CoreText.h>
#import <CoreImage/CoreImage.h>
#import <Metal/Metal.h>
#import <AVFoundation/AVFoundation.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#import <AudioToolbox/AudioToolbox.h>
#import <Security/Security.h>

#include <math.h>
#include <stdlib.h>
#include <string.h>
#include <stdio.h>

// Go callbacks exported from engine_darwin.go
extern void edzetRecorderOnFrame0(uint64_t sessionID, int64_t t0HostNs, int32_t width, int32_t height, double scaleFactor);
extern void edzetRecorderOnWarning(uint64_t sessionID, const char *msg);
extern void edzetRecorderOnError(uint64_t sessionID, const char *msg);
extern int edzetRecorderExportIsCancelled(uint64_t exportID);
extern void edzetRecorderExportProgress(uint64_t exportID, double progress);

static char *edzet_strdup(const char *s) {
    if (!s) return NULL;
    size_t len = strlen(s);
    char *copy = (char *)malloc(len + 1);
    if (copy) {
        memcpy(copy, s, len + 1);
    }
    return copy;
}

static void edzet_set_err(char **errOut, NSString *msg) {
    if (!errOut) return;
    if (!msg) msg = @"unknown error";
    *errOut = edzet_strdup([msg UTF8String]);
}

void edzet_recorder_free_string(char *s) {
    if (s) free(s);
}

static int64_t edzet_host_clock_now_ns(void) {
    CMTime now = CMClockGetTime(CMClockGetHostTimeClock());
    if (!CMTIME_IS_VALID(now) || now.timescale <= 0) return 0;
    CMTime nsTime = CMTimeConvertScale(now, 1000000000, kCMTimeRoundingMethod_Default);
    return (int64_t)nsTime.value;
}

static void edzet_ensure_cg_initialized(void) {
    // Headless Go child binaries (edzet-core under Electron) do not bootstrap
    // NSApplication, so CoreGraphics/SkyLight remains uninitialized until a CG
    // display call runs. Calling CGMainDisplayID() once ensures CGS_REQUIRE_INIT
    // succeeds before ScreenCaptureKit constructs SCContentFilter or SCStream
    // (critical when Electron supplies targetScaleFactor > 0 and skips
    // edzet_display_scale_for_rect).
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        (void)CGMainDisplayID();
    });
}

static int edzet_is_adhoc_signed(void) {
    SecCodeRef selfCode = NULL;
    OSStatus status = SecCodeCopySelf(kSecCSDefaultFlags, &selfCode);
    if (status != errSecSuccess || !selfCode) {
        return 1;
    }
    CFDictionaryRef info = NULL;
    status = SecCodeCopySigningInformation(selfCode, kSecCSSigningInformation, &info);
    CFRelease(selfCode);
    if (status != errSecSuccess || !info) {
        return 1;
    }
    NSDictionary *dict = (__bridge_transfer NSDictionary *)info;
    NSNumber *flagsNum = dict[(__bridge NSString *)kSecCodeInfoFlags];
    uint32_t flags = flagsNum ? [flagsNum unsignedIntValue] : 0;
    if ((flags & kSecCodeSignatureAdhoc) != 0) {
        return 1;
    }
    NSArray *certs = dict[(__bridge NSString *)kSecCodeInfoCertificates];
    if (!certs || [certs count] == 0) {
        return 1;
    }
    return 0;
}

void edzet_recorder_get_capabilities(EdzetRecorderCapabilities *out) {
    if (!out) return;
    memset(out, 0, sizeof(*out));
    @autoreleasepool {
        NSOperatingSystemVersion ver = [[NSProcessInfo processInfo] operatingSystemVersion];
        NSString *verStr = [NSString stringWithFormat:@"%ld.%ld.%ld",
                            (long)ver.majorVersion, (long)ver.minorVersion, (long)ver.patchVersion];
        strlcpy(out->osVersion, [verStr UTF8String], sizeof(out->osVersion));
        out->isAdHocSigned = edzet_is_adhoc_signed();

        if (ver.majorVersion >= 15) {
            out->supported = 1;
            out->supportsDesktopAudio = 1;
            out->supportsMicrophone = 1;
        } else {
            out->supported = 0;
            strlcpy(out->reason, "Screen Recorder requires macOS 15 or newer", sizeof(out->reason));
        }
    }
}

void edzet_recorder_check_permissions(EdzetRecorderPermissions *out) {
    if (!out) return;
    memset(out, 0, sizeof(*out));
    @autoreleasepool {
        @try {
        edzet_ensure_cg_initialized();
        int isAdHoc = edzet_is_adhoc_signed();
        out->isAdHocSigned = isAdHoc;

        // Microphone status (never prompts)
        AVAuthorizationStatus micStatus = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
        switch (micStatus) {
            case AVAuthorizationStatusAuthorized:
                strlcpy(out->microphone, "granted", sizeof(out->microphone));
                break;
            case AVAuthorizationStatusDenied:
            case AVAuthorizationStatusRestricted:
                strlcpy(out->microphone, "denied", sizeof(out->microphone));
                break;
            case AVAuthorizationStatusNotDetermined:
                strlcpy(out->microphone, "not_determined", sizeof(out->microphone));
                break;
            default:
                strlcpy(out->microphone, "unknown", sizeof(out->microphone));
                break;
        }

        // Screen recording status
        BOOL preflight = CGPreflightScreenCaptureAccess();
        if (!preflight) {
            out->granted = 0;
            strlcpy(out->screenRecording, "denied", sizeof(out->screenRecording));
            strlcpy(out->hint,
                    "Click Allow Screen Recording to register Edzet in System Settings, then turn the Edzet switch on.",
                    sizeof(out->hint));
            return;
        }

        // Authoritative SCShareableContent probe (only when preflight is true, so it won't prompt)
        __block BOOL probeOK = NO;
        __block NSString *probeErr = nil;
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        [SCShareableContent getShareableContentExcludingDesktopWindows:YES
                                                   onScreenWindowsOnly:YES
                                                     completionHandler:^(SCShareableContent *content, NSError *error) {
            if (content && !error) {
                probeOK = YES;
            } else if (error) {
                probeErr = [error localizedDescription];
            }
            dispatch_semaphore_signal(sem);
        }];
        dispatch_time_t timeout = dispatch_time(DISPATCH_TIME_NOW, (int64_t)(2 * NSEC_PER_SEC));
        long waited = dispatch_semaphore_wait(sem, timeout);
        if (waited == 0 && probeOK) {
            out->granted = 1;
            strlcpy(out->screenRecording, "granted", sizeof(out->screenRecording));
            if (isAdHoc) {
                strlcpy(out->hint,
                        "Ad-hoc signed build: if capture fails after a rebuild, toggle Edzet off and on in Screen Recording settings.",
                        sizeof(out->hint));
            }
        } else {
            out->granted = 0;
            strlcpy(out->screenRecording, "denied", sizeof(out->screenRecording));
            if (probeErr) {
                strlcpy(out->hint, [probeErr UTF8String], sizeof(out->hint));
            } else {
                strlcpy(out->hint, "Screen Recording permission could not be verified.", sizeof(out->hint));
            }
        }
        } @catch (NSException *ex) {
            out->granted = 0;
            strlcpy(out->screenRecording, "denied", sizeof(out->screenRecording));
            NSString *reason = ex.reason ?: @"Unexpected macOS error checking permissions.";
            strlcpy(out->hint, [reason UTF8String], sizeof(out->hint));
        }
    }
}

int edzet_recorder_open_screen_recording_settings(void) {
    @autoreleasepool {
        @try {
        edzet_ensure_cg_initialized();
        // Trigger macOS TCC registration first so Edzet automatically appears in
        // System Settings > Privacy & Security > Screen & System Audio Recording
        // (and shows macOS's native consent prompt) without manual "+" browsing.
        BOOL granted = CGPreflightScreenCaptureAccess();
        if (!granted) {
            granted = CGRequestScreenCaptureAccess();
            if (!granted) {
                dispatch_semaphore_t sem = dispatch_semaphore_create(0);
                [SCShareableContent getShareableContentExcludingDesktopWindows:NO
                                                           onScreenWindowsOnly:YES
                                                             completionHandler:^(SCShareableContent *content, NSError *error) {
                    (void)content;
                    (void)error;
                    dispatch_semaphore_signal(sem);
                }];
                dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(400 * NSEC_PER_MSEC)));
            }
        }
        if (granted) {
            return 0;
        }
        // NSWorkspace openURL: is thread-safe since macOS 10.10. Never call
        // dispatch_sync(dispatch_get_main_queue(), ...) because edzet-core runs
        // as a headless Go child binary without an AppKit NSRunLoop on thread 0.
        NSURL *url = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"];
        BOOL ok = url ? [[NSWorkspace sharedWorkspace] openURL:url] : NO;
        return ok ? 0 : -1;
        } @catch (NSException *ex) {
            (void)ex;
            return -1;
        }
    }
}

static double edzet_display_scale_for_rect(CGRect targetFrame) {
    CGDirectDisplayID chosen = CGMainDisplayID();
    CGDirectDisplayID displays[16];
    uint32_t count = 0;
    if (CGGetActiveDisplayList(16, displays, &count) == kCGErrorSuccess && count > 0) {
        CGFloat bestArea = 0.0;
        for (uint32_t i = 0; i < count; i++) {
            CGRect bounds = CGDisplayBounds(displays[i]);
            CGRect inter = CGRectIntersection(bounds, targetFrame);
            if (!CGRectIsNull(inter)) {
                CGFloat area = inter.size.width * inter.size.height;
                if (area > bestArea) {
                    bestArea = area;
                    chosen = displays[i];
                }
            }
        }
    }
    CGRect bounds = CGDisplayBounds(chosen);
    double scale = 1.0;
    CGDisplayModeRef mode = CGDisplayCopyDisplayMode(chosen);
    if (mode) {
        if (bounds.size.width > 0.0) {
            double pixelW = (double)CGDisplayModeGetPixelWidth(mode);
            if (pixelW > 0.0) {
                scale = pixelW / bounds.size.width;
            }
        }
        CGDisplayModeRelease(mode);
    }
    if (scale < 1.0) scale = 1.0;
    if (scale > 4.0) scale = 4.0;
    return scale;
}

static SCWindow *edzet_find_largest_window_for_pid(NSArray<SCWindow *> *windows, pid_t pid) {
    if (pid <= 0) return nil;
    SCWindow *best = nil;
    CGFloat bestArea = 0.0;
    for (SCWindow *w in windows) {
        if (w.owningApplication.processID == pid && w.isOnScreen && w.windowLayer == 0 &&
            w.frame.size.width >= 200 && w.frame.size.height >= 200) {
            CGFloat area = w.frame.size.width * w.frame.size.height;
            if (area > bestArea) {
                bestArea = area;
                best = w;
            }
        }
    }
    return best;
}

#pragma mark - Capture Session (SCStream + AVAssetWriter)

static CMSampleBufferRef edzet_copy_sample_buffer_with_offset(CMSampleBufferRef sampleBuffer, CMTime offset) {
    if (!sampleBuffer) return NULL;
    if (CMTIME_IS_INVALID(offset) || CMTimeCompare(offset, kCMTimeZero) == 0) {
        CFRetain(sampleBuffer);
        return sampleBuffer;
    }
    CMItemCount count = 0;
    if (CMSampleBufferGetSampleTimingInfoArray(sampleBuffer, 0, NULL, &count) != noErr || count == 0) {
        CFRetain(sampleBuffer);
        return sampleBuffer;
    }
    CMSampleTimingInfo *timing = (CMSampleTimingInfo *)calloc((size_t)count, sizeof(CMSampleTimingInfo));
    if (!timing) {
        CFRetain(sampleBuffer);
        return sampleBuffer;
    }
    if (CMSampleBufferGetSampleTimingInfoArray(sampleBuffer, count, timing, &count) != noErr) {
        free(timing);
        CFRetain(sampleBuffer);
        return sampleBuffer;
    }
    for (CMItemCount i = 0; i < count; i++) {
        if (CMTIME_IS_VALID(timing[i].presentationTimeStamp)) {
            timing[i].presentationTimeStamp = CMTimeSubtract(timing[i].presentationTimeStamp, offset);
        }
        if (CMTIME_IS_VALID(timing[i].decodeTimeStamp)) {
            timing[i].decodeTimeStamp = CMTimeSubtract(timing[i].decodeTimeStamp, offset);
        }
    }
    CMSampleBufferRef outBuf = NULL;
    OSStatus err = CMSampleBufferCreateCopyWithNewTiming(kCFAllocatorDefault, sampleBuffer, count, timing, &outBuf);
    free(timing);
    if (err != noErr || !outBuf) {
        return NULL;
    }
    return outBuf;
}

@interface EdzetCaptureController : NSObject <SCStreamOutput, SCStreamDelegate>
@property (nonatomic, assign) uint64_t sessionID;
@property (nonatomic, copy) NSString *outputMovPath;
@property (nonatomic, copy) NSString *framesIdxPath;
@property (nonatomic, assign) int fps;
@property (nonatomic, copy) NSString *codec;
@property (nonatomic, assign) BOOL desktopAudio;
@property (nonatomic, copy) NSString *desktopAudioScope;
@property (nonatomic, assign) BOOL microphone;
@property (nonatomic, assign) uintptr_t windowHandle;
@property (nonatomic, assign) uint32_t targetWindowID;
@property (nonatomic, assign) int32_t targetPID;
@property (nonatomic, assign) double targetScaleFactor;

@property (nonatomic, strong) SCStream *stream;
@property (nonatomic, strong) SCStream *desktopAudioStream;
@property (nonatomic, strong) AVAssetWriter *writer;
@property (nonatomic, strong) AVAssetWriterInput *videoInput;
@property (nonatomic, strong) AVAssetWriterInput *desktopAudioInput;
@property (nonatomic, strong) AVAssetWriterInput *micAudioInput;
@property (nonatomic, strong) dispatch_queue_t sampleQueue;

@property (nonatomic, assign) BOOL writerStarted;
@property (atomic, assign) BOOL stopped;
@property (nonatomic, assign) BOOL paused;
@property (nonatomic, assign) BOOL desktopAudioAppendWarned;
@property (nonatomic, assign) BOOL micAudioAppendWarned;
@property (nonatomic, assign) CMTime firstPTS;
@property (nonatomic, assign) CMTime lastVideoPTS;
@property (nonatomic, assign) CMTime lastDesktopAudioPTS;
@property (nonatomic, assign) CMTime lastMicAudioPTS;
@property (nonatomic, assign) CMTime totalPausedTime;
@property (nonatomic, assign) CMTime pauseStartPTS;
@property (nonatomic, assign) int64_t pauseStartHostNs;
@property (nonatomic, assign) int64_t pauseStartMediaMs;
@property (nonatomic, strong) NSMutableArray<NSDictionary *> *pauseSpans;

@property (nonatomic, assign) int32_t width;
@property (nonatomic, assign) int32_t height;
@property (nonatomic, assign) double scaleFactor;
@property (nonatomic, assign) int64_t t0HostNs;
@property (nonatomic, assign) int64_t frameCount;
@property (nonatomic, copy) NSString *warning;
@property (nonatomic, assign) FILE *framesIdxFile;
@end

@implementation EdzetCaptureController

- (instancetype)init {
    self = [super init];
    if (self) {
        _sampleQueue = dispatch_queue_create("com.edzet.recorder.capture", DISPATCH_QUEUE_SERIAL);
        _firstPTS = kCMTimeInvalid;
        _lastVideoPTS = kCMTimeInvalid;
        _lastDesktopAudioPTS = kCMTimeInvalid;
        _lastMicAudioPTS = kCMTimeInvalid;
        _totalPausedTime = kCMTimeZero;
        _pauseStartPTS = kCMTimeInvalid;
        _pauseSpans = [NSMutableArray array];
        _scaleFactor = 2.0;
    }
    return self;
}

- (void)dealloc {
    if (_framesIdxFile) {
        fclose(_framesIdxFile);
        _framesIdxFile = NULL;
    }
}

- (void)appendWarning:(NSString *)msg {
    if (!msg || msg.length == 0) return;
    @synchronized(self) {
        if (!self.warning) {
            self.warning = msg;
        } else {
            self.warning = [NSString stringWithFormat:@"%@; %@", self.warning, msg];
        }
    }
    edzetRecorderOnWarning(self.sessionID, [msg UTF8String]);
}

- (BOOL)startWithError:(NSError **)errorOut {
    edzet_ensure_cg_initialized();
    if (!CGPreflightScreenCaptureAccess()) {
        CGRequestScreenCaptureAccess();
    }
    if (self.microphone) {
        AVAuthorizationStatus micStatus = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
        if (micStatus == AVAuthorizationStatusNotDetermined) {
            // Only prompt directly from this process when its main bundle embeds
            // NSMicrophoneUsageDescription. Under Electron, edzet-core is a headless
            // child Mach-O without an embedded Info.plist, and the signed parent
            // Edzet.app prompts microphone TCC before StartRecording runs;
            // calling requestAccessForMediaType: without a usage description can
            // trigger a macOS TCC SIGABRT.
            id micUsageDesc = [[NSBundle mainBundle] objectForInfoDictionaryKey:@"NSMicrophoneUsageDescription"];
            if (micUsageDesc != nil) {
                dispatch_semaphore_t micSem = dispatch_semaphore_create(0);
                [AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL granted) {
                    (void)granted;
                    dispatch_semaphore_signal(micSem);
                }];
                dispatch_semaphore_wait(micSem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(30 * NSEC_PER_SEC)));
                micStatus = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
            }
        }
        if (micStatus != AVAuthorizationStatusAuthorized) {
            self.microphone = NO;
            [self appendWarning:@"Microphone permission was not granted. Enable Edzet in System Settings → Privacy & Security → Microphone."];
        }
    }

    __block SCShareableContent *shareable = nil;
    __block NSError *contentErr = nil;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    // Query with onScreenWindowsOnly:NO so an explicit targetWindowID from Electron
    // still resolves even if momentarily covered; PID fallback filters on isOnScreen.
    [SCShareableContent getShareableContentExcludingDesktopWindows:YES
                                               onScreenWindowsOnly:NO
                                                 completionHandler:^(SCShareableContent *content, NSError *error) {
        shareable = content;
        contentErr = error;
        dispatch_semaphore_signal(sem);
    }];
    dispatch_time_t timeout = dispatch_time(DISPATCH_TIME_NOW, (int64_t)(5 * NSEC_PER_SEC));
    if (dispatch_semaphore_wait(sem, timeout) != 0) {
        if (errorOut) {
            *errorOut = [NSError errorWithDomain:@"EdzetRecorder" code:1
                                        userInfo:@{NSLocalizedDescriptionKey: @"Timed out querying ScreenCaptureKit windows"}];
        }
        return NO;
    }
    if (contentErr || !shareable) {
        if (errorOut) {
            if (contentErr && (contentErr.code == -3801 || [[contentErr localizedDescription] localizedCaseInsensitiveContainsString:@"declined"] ||
                               [[contentErr localizedDescription] localizedCaseInsensitiveContainsString:@"permission"])) {
                *errorOut = [NSError errorWithDomain:@"EdzetRecorder" code:2
                                            userInfo:@{NSLocalizedDescriptionKey: @"Screen Recording permission is required. Enable Edzet in System Settings → Privacy & Security → Screen & System Audio Recording, then quit and relaunch Edzet."}];
            } else {
                *errorOut = contentErr ?: [NSError errorWithDomain:@"EdzetRecorder" code:2
                                                          userInfo:@{NSLocalizedDescriptionKey: @"ScreenCaptureKit unavailable"}];
            }
        }
        return NO;
    }

    // Resolve target Edzet window without ever calling dispatch_sync(dispatch_get_main_queue(), ...),
    // since edzet-core runs as a child process without an AppKit NSRunLoop on thread 0.
    CGWindowID targetWindowID = (CGWindowID)self.targetWindowID;
    double scale = self.targetScaleFactor;
    if (targetWindowID == 0 && self.windowHandle != 0 && [NSThread isMainThread]) {
        NSWindow *nsWin = (__bridge NSWindow *)(void *)self.windowHandle;
        if (nsWin) {
            NSInteger num = [nsWin windowNumber];
            if (num > 0) {
                targetWindowID = (CGWindowID)num;
            }
            if (scale <= 0 && nsWin.backingScaleFactor > 0) {
                scale = nsWin.backingScaleFactor;
            }
        }
    }

    SCWindow *targetWindow = nil;
    if (targetWindowID != 0) {
        for (SCWindow *w in shareable.windows) {
            if (w.windowID == targetWindowID) {
                targetWindow = w;
                break;
            }
        }
    }
    if (!targetWindow && self.targetPID > 0) {
        targetWindow = edzet_find_largest_window_for_pid(shareable.windows, (pid_t)self.targetPID);
    }
    if (!targetWindow) {
        targetWindow = edzet_find_largest_window_for_pid(shareable.windows, getpid());
    }
    if (!targetWindow) {
        // Under Electron, edzet-core is spawned as a child of the Electron main process.
        targetWindow = edzet_find_largest_window_for_pid(shareable.windows, getppid());
    }
    if (!targetWindow) {
        if (errorOut) {
            *errorOut = [NSError errorWithDomain:@"EdzetRecorder" code:3
                                        userInfo:@{NSLocalizedDescriptionKey: @"Could not locate Edzet window for capture. Make sure the Edzet window is visible and not minimized."}];
        }
        return NO;
    }

    if (scale <= 0) {
        scale = edzet_display_scale_for_rect(targetWindow.frame);
    }
    self.scaleFactor = scale > 0 ? scale : 1.0;
    int32_t pixW = (int32_t)llround(targetWindow.frame.size.width * self.scaleFactor);
    int32_t pixH = (int32_t)llround(targetWindow.frame.size.height * self.scaleFactor);
    // Clamp to even dimensions for H.264/HEVC
    pixW = (pixW / 2) * 2;
    pixH = (pixH / 2) * 2;
    if (pixW < 64) pixW = 64;
    if (pixH < 64) pixH = 64;
    self.width = pixW;
    self.height = pixH;

    // Prepare AVAssetWriter
    NSURL *outURL = [NSURL fileURLWithPath:self.outputMovPath];
    [[NSFileManager defaultManager] removeItemAtURL:outURL error:nil];

    NSError *writerErr = nil;
    self.writer = [AVAssetWriter assetWriterWithURL:outURL fileType:AVFileTypeQuickTimeMovie error:&writerErr];
    if (writerErr || !self.writer) {
        if (errorOut) *errorOut = writerErr;
        return NO;
    }
    self.writer.movieFragmentInterval = CMTimeMakeWithSeconds(2.0, 600);

    AVVideoCodecType codecType = AVVideoCodecTypeH264;
    if (self.codec && [self.codec.lowercaseString isEqualToString:@"hevc"]) {
        codecType = AVVideoCodecTypeHEVC;
    }
    NSDictionary *compressionProps = @{
        AVVideoMaxKeyFrameIntervalDurationKey: @(0.5),
        AVVideoAverageBitRateKey: @(pixW * pixH * 4),
    };
    NSDictionary *videoSettings = @{
        AVVideoCodecKey: codecType,
        AVVideoWidthKey: @(pixW),
        AVVideoHeightKey: @(pixH),
        AVVideoCompressionPropertiesKey: compressionProps,
    };
    self.videoInput = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeVideo outputSettings:videoSettings];
    self.videoInput.expectsMediaDataInRealTime = YES;
    if ([self.writer canAddInput:self.videoInput]) {
        [self.writer addInput:self.videoInput];
    } else {
        self.videoInput = nil;
    }

    NSDictionary *audioSettings = @{
        AVFormatIDKey: @(kAudioFormatMPEG4AAC),
        AVSampleRateKey: @(48000),
        AVNumberOfChannelsKey: @(2),
        AVEncoderBitRateKey: @(192000),
    };
    if (self.desktopAudio) {
        self.desktopAudioInput = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeAudio outputSettings:audioSettings];
        self.desktopAudioInput.expectsMediaDataInRealTime = YES;
        if ([self.writer canAddInput:self.desktopAudioInput]) {
            [self.writer addInput:self.desktopAudioInput];
        } else {
            self.desktopAudioInput = nil;
        }
    }
    if (self.microphone) {
        self.micAudioInput = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeAudio outputSettings:audioSettings];
        self.micAudioInput.expectsMediaDataInRealTime = YES;
        if ([self.writer canAddInput:self.micAudioInput]) {
            [self.writer addInput:self.micAudioInput];
        } else {
            self.micAudioInput = nil;
        }
    }

    if (self.framesIdxPath.length > 0) {
        self.framesIdxFile = fopen([self.framesIdxPath UTF8String], "w");
    }

    // Configure SCStream
    SCContentFilter *filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:targetWindow];
    SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
    config.width = (size_t)pixW;
    config.height = (size_t)pixH;
    config.minimumFrameInterval = CMTimeMake(1, self.fps > 0 ? self.fps : 60);
    config.pixelFormat = kCVPixelFormatType_32BGRA;
    config.showsCursor = YES;
    config.ignoreShadowsSingleWindow = YES;
    config.queueDepth = 6;

    BOOL wantAllDesktopAudio = self.desktopAudio && [self.desktopAudioScope isEqualToString:@"all"];
    if (self.desktopAudio && !wantAllDesktopAudio) {
        config.capturesAudio = YES;
        config.sampleRate = 48000;
        config.channelCount = 2;
    }
    if (self.microphone) {
        if (@available(macOS 15.0, *)) {
            config.captureMicrophone = YES;
        } else {
            [self appendWarning:@"Microphone capture requires macOS 15+"];
        }
    }

    self.stream = [[SCStream alloc] initWithFilter:filter configuration:config delegate:self];
    NSError *addErr = nil;
    if (![self.stream addStreamOutput:self type:SCStreamOutputTypeScreen sampleHandlerQueue:self.sampleQueue error:&addErr]) {
        if (errorOut) *errorOut = addErr;
        return NO;
    }
    if (self.desktopAudio && !wantAllDesktopAudio) {
        NSError *audioOutErr = nil;
        if (![self.stream addStreamOutput:self type:SCStreamOutputTypeAudio sampleHandlerQueue:self.sampleQueue error:&audioOutErr]) {
            [self appendWarning:@"Desktop audio unavailable for this recording"];
        }
    }
    if (self.microphone) {
        if (@available(macOS 15.0, *)) {
            NSError *micOutErr = nil;
            if (![self.stream addStreamOutput:self type:SCStreamOutputTypeMicrophone sampleHandlerQueue:self.sampleQueue error:&micOutErr]) {
                [self appendWarning:@"Microphone audio unavailable for this recording"];
            }
        }
    }

    // Helper to fall back to primary stream audio when all-desktop audio fails
    void (^fallbackToPrimaryAudio)(void) = ^{
        NSError *fbErr = nil;
        BOOL added = [self.stream addStreamOutput:self type:SCStreamOutputTypeAudio sampleHandlerQueue:self.sampleQueue error:&fbErr];
        if (!added) {
            [self appendWarning:@"Desktop audio unavailable for this recording"];
            return;
        }
        config.capturesAudio = YES;
        config.sampleRate = 48000;
        config.channelCount = 2;
        dispatch_semaphore_t updSem = dispatch_semaphore_create(0);
        __block NSError *updErr = nil;
        [self.stream updateConfiguration:config completionHandler:^(NSError *error) {
            updErr = error;
            dispatch_semaphore_signal(updSem);
        }];
        long updWait = dispatch_semaphore_wait(updSem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(3 * NSEC_PER_SEC)));
        if (updWait != 0 || updErr != nil) {
            [self appendWarning:@"Desktop audio unavailable for this recording"];
        } else {
            [self appendWarning:@"All-desktop audio unavailable; falling back to Edzet audio"];
        }
    };

    // Optional secondary display-level audio-only SCStream when desktopAudioScope == "all"
    BOOL needPrimaryAudioFallback = NO;
    if (wantAllDesktopAudio) {
        SCDisplay *display = shareable.displays.firstObject;
        if (display) {
            SCContentFilter *audioFilter = [[SCContentFilter alloc] initWithDisplay:display excludingWindows:@[]];
            SCStreamConfiguration *audioCfg = [[SCStreamConfiguration alloc] init];
            audioCfg.width = 2;
            audioCfg.height = 2;
            audioCfg.minimumFrameInterval = CMTimeMake(1, 1);
            audioCfg.capturesAudio = YES;
            audioCfg.sampleRate = 48000;
            audioCfg.channelCount = 2;
            self.desktopAudioStream = [[SCStream alloc] initWithFilter:audioFilter configuration:audioCfg delegate:self];
            NSError *audioAddErr = nil;
            if (![self.desktopAudioStream addStreamOutput:self type:SCStreamOutputTypeAudio sampleHandlerQueue:self.sampleQueue error:&audioAddErr]) {
                self.desktopAudioStream = nil;
                needPrimaryAudioFallback = YES;
            }
        } else {
            needPrimaryAudioFallback = YES;
        }
    }

    if (![self.writer startWriting]) {
        if (errorOut) *errorOut = self.writer.error ?: [NSError errorWithDomain:@"EdzetRecorder" code:4
                                                                       userInfo:@{NSLocalizedDescriptionKey: @"Failed to start AVAssetWriter"}];
        return NO;
    }

    __block NSError *startErr = nil;
    dispatch_semaphore_t startSem = dispatch_semaphore_create(0);
    [self.stream startCaptureWithCompletionHandler:^(NSError *error) {
        startErr = error;
        dispatch_semaphore_signal(startSem);
    }];
    if (dispatch_semaphore_wait(startSem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(5 * NSEC_PER_SEC))) != 0) {
        self.stopped = YES;
        if (self.writer.status == AVAssetWriterStatusWriting) {
            [self.writer cancelWriting];
        }
        if (errorOut) {
            *errorOut = [NSError errorWithDomain:@"EdzetRecorder" code:5
                                        userInfo:@{NSLocalizedDescriptionKey: @"Timed out starting ScreenCaptureKit stream"}];
        }
        return NO;
    }
    if (startErr) {
        self.stopped = YES;
        if (self.writer.status == AVAssetWriterStatusWriting) {
            [self.writer cancelWriting];
        }
        if (errorOut) *errorOut = startErr;
        return NO;
    }

    if (self.desktopAudioStream) {
        dispatch_semaphore_t audioSem = dispatch_semaphore_create(0);
        __block NSError *audioStartErr = nil;
        [self.desktopAudioStream startCaptureWithCompletionHandler:^(NSError *error) {
            audioStartErr = error;
            dispatch_semaphore_signal(audioSem);
        }];
        long audioWait = dispatch_semaphore_wait(audioSem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(3 * NSEC_PER_SEC)));
        if (audioWait != 0 || audioStartErr != nil) {
            self.desktopAudioStream = nil;
            needPrimaryAudioFallback = YES;
        }
    }

    if (needPrimaryAudioFallback) {
        fallbackToPrimaryAudio();
    }

    return YES;
}

- (void)stream:(SCStream *)stream didOutputSampleBuffer:(CMSampleBufferRef)sampleBuffer ofType:(SCStreamOutputType)type {
    if (self.stopped || !sampleBuffer || !CMSampleBufferDataIsReady(sampleBuffer)) {
        return;
    }
    // Ignore video frames from the secondary audio-only stream
    if (stream == self.desktopAudioStream && type == SCStreamOutputTypeScreen) {
        return;
    }

    CMTime pts = CMSampleBufferGetPresentationTimeStamp(sampleBuffer);
    if (!CMTIME_IS_VALID(pts)) return;

    if (self.paused) {
        return;
    }

    if (type == SCStreamOutputTypeScreen) {
        // Guard against ScreenCaptureKit idle/blank/status-only frames before anchoring Frame 0
        CFArrayRef attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, false);
        if (!attachments || CFArrayGetCount(attachments) == 0) {
            return;
        }
        NSDictionary *att = (__bridge NSDictionary *)CFArrayGetValueAtIndex(attachments, 0);
        NSNumber *statusNum = att[SCStreamFrameInfoStatus];
        if (!statusNum || [statusNum integerValue] != SCFrameStatusComplete) {
            return;
        }
        if (CMSampleBufferGetImageBuffer(sampleBuffer) == NULL) {
            return;
        }

        CMSampleBufferRef adjusted = edzet_copy_sample_buffer_with_offset(sampleBuffer, self.totalPausedTime);
        if (!adjusted) {
            return;
        }
        CMTime adjPTS = CMSampleBufferGetPresentationTimeStamp(adjusted);
        if (!self.writerStarted) {
            if (self.writer.status != AVAssetWriterStatusWriting) {
                CFRelease(adjusted);
                return;
            }
            self.writerStarted = YES;
            self.firstPTS = adjPTS;
            self.t0HostNs = edzet_host_clock_now_ns();
            [self.writer startSessionAtSourceTime:adjPTS];
            edzetRecorderOnFrame0(self.sessionID, self.t0HostNs, self.width, self.height, self.scaleFactor);
        }
        // Guard strictly monotonic video PTS so pause/resume clock skew cannot poison AVAssetWriter.
        BOOL videoInOrder = CMTIME_IS_VALID(adjPTS) &&
                            CMTimeCompare(adjPTS, self.firstPTS) >= 0 &&
                            (CMTIME_IS_INVALID(self.lastVideoPTS) || CMTimeCompare(adjPTS, self.lastVideoPTS) > 0);
        if (videoInOrder && self.writer.status == AVAssetWriterStatusWriting && self.videoInput && self.videoInput.readyForMoreMediaData) {
            if ([self.videoInput appendSampleBuffer:adjusted]) {
                self.lastVideoPTS = adjPTS;
                self.frameCount++;
                CMTime rel = CMTimeSubtract(adjPTS, self.firstPTS);
                int64_t mediaNs = (int64_t)CMTimeConvertScale(rel, 1000000000, kCMTimeRoundingMethod_Default).value;
                if (mediaNs < 0) mediaNs = 0;
                if (self.framesIdxFile) {
                    fprintf(self.framesIdxFile, "{\"mediaNs\":%lld}\n", (long long)mediaNs);
                }
            }
        }
        CFRelease(adjusted);
    } else if (type == SCStreamOutputTypeAudio) {
        if (!self.writerStarted || !self.desktopAudioInput || self.writer.status != AVAssetWriterStatusWriting) return;
        CMSampleBufferRef adjusted = edzet_copy_sample_buffer_with_offset(sampleBuffer, self.totalPausedTime);
        if (adjusted) {
            CMTime audioPTS = CMSampleBufferGetPresentationTimeStamp(adjusted);
            BOOL inOrder = CMTIME_IS_VALID(audioPTS) &&
                           CMTimeCompare(audioPTS, self.firstPTS) >= 0 &&
                           (CMTIME_IS_INVALID(self.lastDesktopAudioPTS) || CMTimeCompare(audioPTS, self.lastDesktopAudioPTS) > 0);
            if (inOrder && self.desktopAudioInput.readyForMoreMediaData) {
                if ([self.desktopAudioInput appendSampleBuffer:adjusted]) {
                    self.lastDesktopAudioPTS = audioPTS;
                } else if (!self.desktopAudioAppendWarned) {
                    self.desktopAudioAppendWarned = YES;
                    [self appendWarning:@"Desktop audio sample append failed"];
                }
            }
            CFRelease(adjusted);
        }
    } else {
        if (@available(macOS 15.0, *)) {
            if (type == SCStreamOutputTypeMicrophone) {
                if (!self.writerStarted || !self.micAudioInput || self.writer.status != AVAssetWriterStatusWriting) return;
                CMSampleBufferRef adjusted = edzet_copy_sample_buffer_with_offset(sampleBuffer, self.totalPausedTime);
                if (adjusted) {
                    CMTime micPTS = CMSampleBufferGetPresentationTimeStamp(adjusted);
                    BOOL inOrder = CMTIME_IS_VALID(micPTS) &&
                                   CMTimeCompare(micPTS, self.firstPTS) >= 0 &&
                                   (CMTIME_IS_INVALID(self.lastMicAudioPTS) || CMTimeCompare(micPTS, self.lastMicAudioPTS) > 0);
                    if (inOrder && self.micAudioInput.readyForMoreMediaData) {
                        if ([self.micAudioInput appendSampleBuffer:adjusted]) {
                            self.lastMicAudioPTS = micPTS;
                        } else if (!self.micAudioAppendWarned) {
                            self.micAudioAppendWarned = YES;
                            [self appendWarning:@"Microphone audio sample append failed"];
                        }
                    }
                    CFRelease(adjusted);
                }
            }
        }
    }
}

- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
    if (error && !self.stopped) {
        if (stream == self.desktopAudioStream) {
            [self appendWarning:[NSString stringWithFormat:@"Desktop audio stream stopped: %@", [error localizedDescription]]];
            return;
        }
        self.stopped = YES;
        edzetRecorderOnError(self.sessionID, [[error localizedDescription] UTF8String]);
    }
}

- (void)pauseCapture {
    dispatch_sync(self.sampleQueue, ^{
        if (self.paused || self.stopped) return;
        self.paused = YES;
        self.pauseStartHostNs = edzet_host_clock_now_ns();
        self.pauseStartPTS = CMClockGetTime(CMClockGetHostTimeClock());
        int64_t mediaMs = 0;
        if (self.writerStarted && CMTIME_IS_VALID(self.lastVideoPTS) && CMTIME_IS_VALID(self.firstPTS)) {
            mediaMs = (int64_t)llround(CMTimeGetSeconds(CMTimeSubtract(self.lastVideoPTS, self.firstPTS)) * 1000.0);
        }
        self.pauseStartMediaMs = mediaMs;
    });
}

- (void)resumeCapture {
    dispatch_sync(self.sampleQueue, ^{
        if (!self.paused || self.stopped) return;
        CMTime nowPTS = CMClockGetTime(CMClockGetHostTimeClock());
        int64_t nowHostNs = edzet_host_clock_now_ns();
        if (CMTIME_IS_VALID(self.pauseStartPTS) && CMTIME_IS_VALID(nowPTS)) {
            CMTime delta = CMTimeSubtract(nowPTS, self.pauseStartPTS);
            if (CMTimeCompare(delta, kCMTimeZero) > 0) {
                self.totalPausedTime = CMTimeAdd(self.totalPausedTime, delta);
            }
        }
        [self.pauseSpans addObject:@{
            @"startHostNs": @(self.pauseStartHostNs),
            @"endHostNs": @(nowHostNs),
            @"startMediaMs": @(self.pauseStartMediaMs),
            @"endMediaMs": @(self.pauseStartMediaMs),
        }];
        self.paused = NO;
    });
}

- (void)stopStreamsWithTimeoutSeconds:(int64_t)timeoutSec {
    SCStream *audioStream = self.desktopAudioStream;
    SCStream *primaryStream = self.stream;
    self.desktopAudioStream = nil;
    self.stream = nil;

    if (!audioStream && !primaryStream) {
        return;
    }

    dispatch_group_t stopGroup = dispatch_group_create();
    if (audioStream) {
        dispatch_group_enter(stopGroup);
        [audioStream stopCaptureWithCompletionHandler:^(NSError *error) {
            (void)error;
            dispatch_group_leave(stopGroup);
        }];
    }
    if (primaryStream) {
        dispatch_group_enter(stopGroup);
        [primaryStream stopCaptureWithCompletionHandler:^(NSError *error) {
            (void)error;
            dispatch_group_leave(stopGroup);
        }];
    }
    dispatch_group_wait(stopGroup, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(timeoutSec * NSEC_PER_SEC)));
}

- (BOOL)stopWithResult:(EdzetCaptureStopResult *)outResult error:(NSError **)errorOut {
    // Flip atomic stopped flag first so any already-queued sample callbacks on
    // sampleQueue short-circuit immediately instead of encoding more frames.
    self.stopped = YES;

    dispatch_sync(self.sampleQueue, ^{
        if (self.paused) {
            // Close open pause span
            int64_t nowHostNs = edzet_host_clock_now_ns();
            [self.pauseSpans addObject:@{
                @"startHostNs": @(self.pauseStartHostNs),
                @"endHostNs": @(nowHostNs),
                @"startMediaMs": @(self.pauseStartMediaMs),
                @"endMediaMs": @(self.pauseStartMediaMs),
            }];
            self.paused = NO;
        }
    });

    [self stopStreamsWithTimeoutSeconds:5];

    // Drain sampleQueue
    dispatch_sync(self.sampleQueue, ^{
        if (self.framesIdxFile) {
            fflush(self.framesIdxFile);
            fclose(self.framesIdxFile);
            self.framesIdxFile = NULL;
        }
    });

    if (self.writerStarted) {
        AVAssetWriterStatus status = self.writer ? self.writer.status : AVAssetWriterStatusUnknown;
        if (status == AVAssetWriterStatusFailed) {
            if (errorOut) {
                *errorOut = self.writer.error ?: [NSError errorWithDomain:@"EdzetRecorder" code:7
                                                                userInfo:@{NSLocalizedDescriptionKey: @"Recording writer failed before stop"}];
            }
            return NO;
        }
        if (status == AVAssetWriterStatusCancelled) {
            if (errorOut) {
                *errorOut = [NSError errorWithDomain:@"EdzetRecorder" code:8
                                            userInfo:@{NSLocalizedDescriptionKey: @"Recording writer was cancelled"}];
            }
            return NO;
        }
        if (status == AVAssetWriterStatusWriting) {
            [self.videoInput markAsFinished];
            [self.desktopAudioInput markAsFinished];
            [self.micAudioInput markAsFinished];
            dispatch_semaphore_t wSem = dispatch_semaphore_create(0);
            [self.writer finishWritingWithCompletionHandler:^{
                dispatch_semaphore_signal(wSem);
            }];
            if (dispatch_semaphore_wait(wSem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(20 * NSEC_PER_SEC))) != 0) {
                if (self.writer.status == AVAssetWriterStatusWriting) {
                    [self.writer cancelWriting];
                }
                if (errorOut) {
                    *errorOut = [NSError errorWithDomain:@"EdzetRecorder" code:6
                                                userInfo:@{NSLocalizedDescriptionKey: @"Timed out finalizing recording"}];
                }
                return NO;
            }
            if (self.writer.status == AVAssetWriterStatusFailed) {
                if (errorOut) *errorOut = self.writer.error;
                return NO;
            }
        }
    } else if (self.writer && self.writer.status == AVAssetWriterStatusWriting) {
        [self.writer cancelWriting];
    }

    if (outResult) {
        memset(outResult, 0, sizeof(*outResult));
        int64_t durMs = 0;
        if (self.writerStarted && CMTIME_IS_VALID(self.lastVideoPTS) && CMTIME_IS_VALID(self.firstPTS)) {
            durMs = (int64_t)llround(CMTimeGetSeconds(CMTimeSubtract(self.lastVideoPTS, self.firstPTS)) * 1000.0);
        }
        if (durMs < 0) durMs = 0;
        outResult->durationMediaMs = durMs;
        outResult->width = self.width;
        outResult->height = self.height;
        outResult->scaleFactor = self.scaleFactor;
        outResult->t0HostNs = self.t0HostNs;
        outResult->frameCount = self.frameCount;

        NSDictionary *attrs = [[NSFileManager defaultManager] attributesOfItemAtPath:self.outputMovPath error:nil];
        outResult->rawBytes = [attrs[NSFileSize] longLongValue];

        if (self.pauseSpans.count > 0) {
            NSData *jsonData = [NSJSONSerialization dataWithJSONObject:self.pauseSpans options:0 error:nil];
            if (jsonData) {
                NSString *jsonStr = [[NSString alloc] initWithData:jsonData encoding:NSUTF8StringEncoding];
                outResult->pauseSpansJSON = edzet_strdup([jsonStr UTF8String]);
            }
        }
        NSString *warnCopy = nil;
        @synchronized(self) {
            warnCopy = [self.warning copy];
        }
        if (warnCopy.length > 0) {
            outResult->warning = edzet_strdup([warnCopy UTF8String]);
        }
    }
    return YES;
}

- (void)cancelCapture {
    self.stopped = YES;
    dispatch_sync(self.sampleQueue, ^{
        self.paused = NO;
    });
    [self stopStreamsWithTimeoutSeconds:3];
    // Drain sampleQueue after streams stop before closing files or cancelling writer
    dispatch_sync(self.sampleQueue, ^{
        if (self.framesIdxFile) {
            fclose(self.framesIdxFile);
            self.framesIdxFile = NULL;
        }
    });
    if (self.writer && self.writer.status == AVAssetWriterStatusWriting) {
        [self.writer cancelWriting];
    }
    if (self.outputMovPath.length > 0) {
        [[NSFileManager defaultManager] removeItemAtPath:self.outputMovPath error:nil];
    }
    if (self.framesIdxPath.length > 0) {
        [[NSFileManager defaultManager] removeItemAtPath:self.framesIdxPath error:nil];
    }
}

@end

void *edzet_recorder_start_capture(const EdzetCaptureConfig *cfg, char **errOut) {
    if (!cfg || !cfg->outputMovPath) {
        edzet_set_err(errOut, @"invalid capture config");
        return NULL;
    }
    @autoreleasepool {
        @try {
            EdzetCaptureController *ctrl = [[EdzetCaptureController alloc] init];
            ctrl.sessionID = cfg->sessionID;
            ctrl.outputMovPath = [NSString stringWithUTF8String:cfg->outputMovPath];
            ctrl.framesIdxPath = cfg->framesIdxPath ? [NSString stringWithUTF8String:cfg->framesIdxPath] : @"";
            ctrl.fps = cfg->fps > 0 ? cfg->fps : 60;
            ctrl.codec = cfg->codec ? [NSString stringWithUTF8String:cfg->codec] : @"h264";
            ctrl.desktopAudio = cfg->desktopAudio != 0;
            ctrl.desktopAudioScope = cfg->desktopAudioScope ? [NSString stringWithUTF8String:cfg->desktopAudioScope] : @"edzet";
            ctrl.microphone = cfg->microphone != 0;
            ctrl.windowHandle = cfg->windowHandle;
            ctrl.targetWindowID = cfg->targetWindowID;
            ctrl.targetPID = cfg->targetPID;
            ctrl.targetScaleFactor = cfg->targetScaleFactor;

            NSError *err = nil;
            if (![ctrl startWithError:&err]) {
                edzet_set_err(errOut, err ? [err localizedDescription] : @"failed to start capture");
                return NULL;
            }
            return (void *)CFBridgingRetain(ctrl);
        } @catch (NSException *ex) {
            NSString *msg = [NSString stringWithFormat:@"Native capture failed (%@): %@", ex.name ?: @"NSException", ex.reason ?: @"unknown error"];
            edzet_set_err(errOut, msg);
            return NULL;
        }
    }
}

int edzet_recorder_pause_capture(void *handle, char **errOut) {
    if (!handle) {
        edzet_set_err(errOut, @"nil capture handle");
        return -1;
    }
    @autoreleasepool {
        @try {
            EdzetCaptureController *ctrl = (__bridge EdzetCaptureController *)handle;
            [ctrl pauseCapture];
            return 0;
        } @catch (NSException *ex) {
            edzet_set_err(errOut, ex.reason ?: @"pause failed");
            return -1;
        }
    }
}

int edzet_recorder_resume_capture(void *handle, char **errOut) {
    if (!handle) {
        edzet_set_err(errOut, @"nil capture handle");
        return -1;
    }
    @autoreleasepool {
        @try {
            EdzetCaptureController *ctrl = (__bridge EdzetCaptureController *)handle;
            [ctrl resumeCapture];
            return 0;
        } @catch (NSException *ex) {
            edzet_set_err(errOut, ex.reason ?: @"resume failed");
            return -1;
        }
    }
}

int edzet_recorder_stop_capture(void *handle, EdzetCaptureStopResult *out, char **errOut) {
    if (!handle) {
        edzet_set_err(errOut, @"nil capture handle");
        return -1;
    }
    @autoreleasepool {
        @try {
            EdzetCaptureController *ctrl = (__bridge EdzetCaptureController *)handle;
            NSError *err = nil;
            if (![ctrl stopWithResult:out error:&err]) {
                edzet_set_err(errOut, err ? [err localizedDescription] : @"failed to stop capture");
                return -1;
            }
            return 0;
        } @catch (NSException *ex) {
            edzet_set_err(errOut, ex.reason ?: @"stop failed");
            return -1;
        }
    }
}

int edzet_recorder_cancel_capture(void *handle, char **errOut) {
    if (!handle) {
        edzet_set_err(errOut, @"nil capture handle");
        return -1;
    }
    @autoreleasepool {
        @try {
            EdzetCaptureController *ctrl = (__bridge EdzetCaptureController *)handle;
            [ctrl cancelCapture];
            return 0;
        } @catch (NSException *ex) {
            edzet_set_err(errOut, ex.reason ?: @"cancel failed");
            return -1;
        }
    }
}

void edzet_recorder_free_capture(void *handle) {
    if (!handle) return;
    @autoreleasepool {
        EdzetCaptureController *ctrl = (__bridge_transfer EdzetCaptureController *)handle;
        (void)ctrl;
    }
}

#pragma mark - Native Metal Export Compositor

static BOOL edzet_parse_hex_color(NSString *hex, CGFloat *r, CGFloat *g, CGFloat *b, CGFloat *a) {
    if (!hex || ![hex isKindOfClass:[NSString class]]) return NO;
    NSString *s = [hex stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    if ([s hasPrefix:@"#"]) s = [s substringFromIndex:1];
    unsigned int val = 0;
    if (s.length == 6) {
        if (![[NSScanner scannerWithString:s] scanHexInt:&val]) return NO;
        *r = ((val >> 16) & 0xFF) / 255.0;
        *g = ((val >> 8) & 0xFF) / 255.0;
        *b = (val & 0xFF) / 255.0;
        *a = 1.0;
        return YES;
    } else if (s.length == 8) {
        if (![[NSScanner scannerWithString:s] scanHexInt:&val]) return NO;
        *r = ((val >> 24) & 0xFF) / 255.0;
        *g = ((val >> 16) & 0xFF) / 255.0;
        *b = ((val >> 8) & 0xFF) / 255.0;
        *a = (val & 0xFF) / 255.0;
        return YES;
    }
    return NO;
}

static CIImage *edzet_build_background_image(NSDictionary *bgDict, int outW, int outH) {
    NSString *kind = bgDict[@"kind"] ?: @"solid";
    NSArray *colors = bgDict[@"colors"];
    double angleDeg = [bgDict[@"angleDeg"] doubleValue];

    if ([kind isEqualToString:@"solid"] || ![colors isKindOfClass:[NSArray class]] || colors.count < 2) {
        CGFloat r = 0.07, g = 0.08, b = 0.10, a = 1.0;
        if ([colors isKindOfClass:[NSArray class]] && colors.count >= 1) {
            edzet_parse_hex_color(colors[0], &r, &g, &b, &a);
        }
        CIColor *c = [CIColor colorWithRed:r green:g blue:b alpha:a];
        return [[CIImage imageWithColor:c] imageByCroppingToRect:CGRectMake(0, 0, outW, outH)];
    }

    // Render multi-stop angled linear gradient with CoreGraphics (matches CSS linear-gradient(angleDeg, ...))
    CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef ctx = CGBitmapContextCreate(NULL, (size_t)outW, (size_t)outH, 8, (size_t)outW * 4, cs,
                                             kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
    if (!ctx) {
        CGColorSpaceRelease(cs);
        return [[CIImage imageWithColor:[CIColor blackColor]] imageByCroppingToRect:CGRectMake(0, 0, outW, outH)];
    }

    NSUInteger count = colors.count;
    CGFloat *components = (CGFloat *)calloc(count * 4, sizeof(CGFloat));
    CGFloat *locations = (CGFloat *)calloc(count, sizeof(CGFloat));
    for (NSUInteger i = 0; i < count; i++) {
        CGFloat r = 0.07, g = 0.08, b = 0.10, a = 1.0;
        edzet_parse_hex_color(colors[i], &r, &g, &b, &a);
        components[i * 4 + 0] = r;
        components[i * 4 + 1] = g;
        components[i * 4 + 2] = b;
        components[i * 4 + 3] = a;
        locations[i] = (count > 1) ? ((CGFloat)i / (CGFloat)(count - 1)) : 0.0;
    }

    CGGradientRef grad = CGGradientCreateWithColorComponents(cs, components, locations, count);
    double rad = angleDeg * M_PI / 180.0;
    // CSS 0deg = up, 90deg = right, 135deg = bottom-right. In CG (y-up), (sin(rad), cos(rad)) matches CSS!
    double dx = sin(rad);
    double dy = cos(rad);
    double halfLen = (fabs(dx) * outW + fabs(dy) * outH) * 0.5;
    CGPoint center = CGPointMake(outW * 0.5, outH * 0.5);
    CGPoint startPt = CGPointMake(center.x - dx * halfLen, center.y - dy * halfLen);
    CGPoint endPt = CGPointMake(center.x + dx * halfLen, center.y + dy * halfLen);

    CGContextDrawLinearGradient(ctx, grad, startPt, endPt,
                                kCGGradientDrawsBeforeStartLocation | kCGGradientDrawsAfterEndLocation);
    CGImageRef cgImg = CGBitmapContextCreateImage(ctx);
    CIImage *ciImg = cgImg ? [CIImage imageWithCGImage:cgImg] : nil;

    if (cgImg) CGImageRelease(cgImg);
    CGGradientRelease(grad);
    free(components);
    free(locations);
    CGContextRelease(ctx);
    CGColorSpaceRelease(cs);

    if (!ciImg) {
        return [[CIImage imageWithColor:[CIColor blackColor]] imageByCroppingToRect:CGRectMake(0, 0, outW, outH)];
    }
    return [ciImg imageByCroppingToRect:CGRectMake(0, 0, outW, outH)];
}

static BOOL edzet_parse_rect4(id val, double outRect[4]) {
    if (![val isKindOfClass:[NSArray class]]) return NO;
    NSArray *arr = (NSArray *)val;
    if (arr.count != 4) return NO;
    double x = [arr[0] doubleValue];
    double y = [arr[1] doubleValue];
    double w = [arr[2] doubleValue];
    double h = [arr[3] doubleValue];
    if (isnan(x) || isnan(y) || isnan(w) || isnan(h)) return NO;
    if (x < 0.0) x = 0.0;
    if (x > 0.95) x = 0.95;
    if (y < 0.0) y = 0.0;
    if (y > 0.95) y = 0.95;
    if (w < 0.05) w = 0.05;
    if (x + w > 1.0) w = 1.0 - x;
    if (h < 0.05) h = 0.05;
    if (y + h > 1.0) h = 1.0 - y;
    outRect[0] = x;
    outRect[1] = y;
    outRect[2] = w;
    outRect[3] = h;
    return YES;
}

static void edzet_eval_camera_state(
    NSArray<NSDictionary *> *keyframes,
    double srcMs,
    double *outZoom,
    double *outCX,
    double *outCY,
    BOOL *outHasCrop,
    double outCrop[4],
    BOOL *outHasSplit,
    double outSplitTop[4],
    double outSplitBot[4]
) {
    double zoom = 1.0, cx = 0.5, cy = 0.5;
    BOOL hasCrop = NO;
    BOOL hasSplit = NO;
    double crop[4] = {0, 0, 1, 1};
    double sTop[4] = {0, 0, 1, 1};
    double sBot[4] = {0, 0, 1, 1};

    if (keyframes && keyframes.count > 0) {
        NSInteger activeIdx = -1;
        for (NSInteger i = 0; i < (NSInteger)keyframes.count; i++) {
            double t = [keyframes[i][@"srcTimeMs"] doubleValue];
            if (t <= srcMs) {
                activeIdx = i;
            } else {
                break;
            }
        }
        NSDictionary *cur = (activeIdx < 0) ? keyframes[0] : keyframes[activeIdx];
        zoom = [cur[@"zoom"] doubleValue];
        cx = [cur[@"cx"] doubleValue];
        cy = [cur[@"cy"] doubleValue];
        hasCrop = edzet_parse_rect4(cur[@"cropRect"], crop);
        BOOL curTopOK = edzet_parse_rect4(cur[@"splitTopRect"], sTop);
        BOOL curBotOK = edzet_parse_rect4(cur[@"splitBottomRect"], sBot);
        hasSplit = curTopOK && curBotOK;

        if (activeIdx > 0) {
            double curT = [cur[@"srcTimeMs"] doubleValue];
            double easeMs = [cur[@"easeMs"] doubleValue];
            if (easeMs > 0 && srcMs < curT + easeMs) {
                NSDictionary *prev = keyframes[activeIdx - 1];
                double pZoom = [prev[@"zoom"] doubleValue];
                double pCX = [prev[@"cx"] doubleValue];
                double pCY = [prev[@"cy"] doubleValue];
                double u = (srcMs - curT) / easeMs;
                if (u < 0.0) u = 0.0;
                if (u > 1.0) u = 1.0;
                // Cubic ease-in-out
                double e = (u < 0.5) ? (4.0 * u * u * u) : (1.0 - pow(-2.0 * u + 2.0, 3.0) * 0.5);
                zoom = pZoom + (zoom - pZoom) * e;
                cx = pCX + (cx - pCX) * e;
                cy = pCY + (cy - pCY) * e;

                double pCrop[4];
                if (hasCrop) {
                    if (edzet_parse_rect4(prev[@"cropRect"], pCrop)) {
                        for (int k = 0; k < 4; k++) {
                            crop[k] = pCrop[k] + (crop[k] - pCrop[k]) * e;
                        }
                    } else {
                        double fullRect[4] = {0.0, 0.0, 1.0, 1.0};
                        for (int k = 0; k < 4; k++) {
                            crop[k] = fullRect[k] + (crop[k] - fullRect[k]) * e;
                        }
                    }
                } else if (edzet_parse_rect4(prev[@"cropRect"], pCrop)) {
                    hasCrop = YES;
                    double fullRect[4] = {0.0, 0.0, 1.0, 1.0};
                    for (int k = 0; k < 4; k++) {
                        crop[k] = pCrop[k] + (fullRect[k] - pCrop[k]) * e;
                    }
                }
                double pTop[4], pBot[4];
                if (hasSplit && edzet_parse_rect4(prev[@"splitTopRect"], pTop) && edzet_parse_rect4(prev[@"splitBottomRect"], pBot)) {
                    for (int k = 0; k < 4; k++) {
                        sTop[k] = pTop[k] + (sTop[k] - pTop[k]) * e;
                        sBot[k] = pBot[k] + (sBot[k] - pBot[k]) * e;
                    }
                }
            }
        }
    }
    if (zoom < 1.0) zoom = 1.0;
    if (zoom > 4.0) zoom = 4.0;
    if (cx < 0.0) cx = 0.0;
    if (cx > 1.0) cx = 1.0;
    if (cy < 0.0) cy = 0.0;
    if (cy > 1.0) cy = 1.0;

    *outZoom = zoom;
    *outCX = cx;
    *outCY = cy;
    *outHasCrop = hasCrop;
    *outHasSplit = hasSplit;
    for (int k = 0; k < 4; k++) {
        outCrop[k] = crop[k];
        outSplitTop[k] = sTop[k];
        outSplitBot[k] = sBot[k];
    }
}

static CVPixelBufferRef edzet_create_metal_pixel_buffer(int width, int height) {
    if (width <= 0 || height <= 0) return NULL;
    NSDictionary *attrs = @{
        (NSString *)kCVPixelBufferIOSurfacePropertiesKey: @{},
        (NSString *)kCVPixelBufferMetalCompatibilityKey: @(YES),
        (NSString *)kCVPixelBufferCGImageCompatibilityKey: @(YES),
    };
    CVPixelBufferRef pb = NULL;
    CVReturn ret = CVPixelBufferCreate(kCFAllocatorDefault, (size_t)width, (size_t)height,
                                       kCVPixelFormatType_32BGRA, (__bridge CFDictionaryRef)attrs, &pb);
    return (ret == kCVReturnSuccess) ? pb : NULL;
}

static CIContext *edzet_shared_export_ci_context(void) {
    static CIContext *sharedCtx = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        id<MTLDevice> mtlDevice = MTLCreateSystemDefaultDevice();
        if (mtlDevice) {
            CGColorSpaceRef workCS = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
            sharedCtx = [CIContext contextWithMTLDevice:mtlDevice options:@{
                kCIContextWorkingColorSpace: (__bridge id)workCS,
                kCIContextWorkingFormat: @(kCIFormatRGBA8),
                kCIContextCacheIntermediates: @(NO),
            }];
            if (workCS) CGColorSpaceRelease(workCS);
        }
        if (!sharedCtx) {
            sharedCtx = [CIContext contextWithOptions:@{kCIContextUseSoftwareRenderer: @(YES)}];
        }
    });
    return sharedCtx;
}

typedef NS_ENUM(int, EdzetShadowKind) {
    EdzetShadowNone = 0,
    EdzetShadowSubtle = 1,
    EdzetShadowElevated = 2,
};

@interface EdzetCardDecorationEntry : NSObject
@property (nonatomic, assign) int width;
@property (nonatomic, assign) int height;
@property (nonatomic, assign) int radiusTenths;
@property (nonatomic, assign) EdzetShadowKind shadowKind;
@property (nonatomic, assign) int shadowPad;
@property (nonatomic, assign) double shadowOffsetY;
@property (nonatomic, assign) CVPixelBufferRef shadowPB;
@property (nonatomic, strong) CIImage *shadowImage;
@property (nonatomic, assign) CVPixelBufferRef maskPB;
@property (nonatomic, strong) CIImage *maskImage;
@end

@implementation EdzetCardDecorationEntry
- (void)dealloc {
    if (_shadowPB) {
        CVPixelBufferRelease(_shadowPB);
        _shadowPB = NULL;
    }
    if (_maskPB) {
        CVPixelBufferRelease(_maskPB);
        _maskPB = NULL;
    }
}
@end

// Per-export-job bounded LRU cache for GPU-materialized blurred drop shadows,
// rounded-rect alpha masks, and static single-card backdrop+shadow layers.
// Eliminates per-frame radius-28 CIGaussianBlur & CIRoundedRectangleGenerator work
// while keeping GPU memory strictly bounded on long exports or smooth card morphs.
@interface EdzetCardDecorationCache : NSObject
@property (nonatomic, strong) CIContext *ciContext;
@property (nonatomic, assign) CGColorSpaceRef colorSpace;
@property (nonatomic, assign) NSUInteger maxEntries;
@property (nonatomic, strong) NSMutableArray<EdzetCardDecorationEntry *> *entries;

// 1-slot cache for static (bgImage + card shadow) when card placement is stationary.
@property (nonatomic, assign) BOOL hasBgShadow;
@property (nonatomic, assign) int bgShadowX;
@property (nonatomic, assign) int bgShadowY;
@property (nonatomic, assign) int bgShadowW;
@property (nonatomic, assign) int bgShadowH;
@property (nonatomic, assign) int bgShadowRadiusTenths;
@property (nonatomic, assign) EdzetShadowKind bgShadowKind;
@property (nonatomic, assign) CVPixelBufferRef bgShadowPB;
@property (nonatomic, strong) CIImage *bgShadowImage;

- (instancetype)initWithCIContext:(CIContext *)ctx colorSpace:(CGColorSpaceRef)cs maxEntries:(NSUInteger)maxEntries;
- (EdzetCardDecorationEntry *)entryForWidth:(double)drawW
                                     height:(double)drawH
                               cornerRadius:(double)cornerRadius
                                shadowStyle:(NSString *)shadowStyle;
- (CIImage *)bgWithShadowForBase:(CIImage *)bgImage
                           entry:(EdzetCardDecorationEntry *)entry
                           drawX:(double)drawX
                           drawY:(double)drawY
                            outW:(int)outW
                            outH:(int)outH;
@end

@implementation EdzetCardDecorationCache

- (instancetype)initWithCIContext:(CIContext *)ctx colorSpace:(CGColorSpaceRef)cs maxEntries:(NSUInteger)maxEntries {
    self = [super init];
    if (self) {
        _ciContext = ctx;
        _colorSpace = cs ? CGColorSpaceRetain(cs) : NULL;
        _maxEntries = maxEntries > 0 ? maxEntries : 16;
        _entries = [NSMutableArray arrayWithCapacity:_maxEntries];
    }
    return self;
}

- (void)dealloc {
    if (_bgShadowPB) {
        CVPixelBufferRelease(_bgShadowPB);
        _bgShadowPB = NULL;
    }
    if (_colorSpace) {
        CGColorSpaceRelease(_colorSpace);
        _colorSpace = NULL;
    }
}

- (EdzetCardDecorationEntry *)entryForWidth:(double)drawW
                                     height:(double)drawH
                               cornerRadius:(double)cornerRadius
                                shadowStyle:(NSString *)shadowStyle {
    int w = (int)llround(drawW);
    int h = (int)llround(drawH);
    int rTenths = (cornerRadius > 0.5) ? (int)llround(cornerRadius * 10.0) : 0;
    EdzetShadowKind sk = EdzetShadowNone;
    if ([shadowStyle isEqualToString:@"elevated"]) {
        sk = EdzetShadowElevated;
    } else if ([shadowStyle isEqualToString:@"subtle"]) {
        sk = EdzetShadowSubtle;
    }
    if (w <= 0 || h <= 0 || (rTenths == 0 && sk == EdzetShadowNone)) {
        return nil;
    }

    NSUInteger count = self.entries.count;
    for (NSUInteger i = 0; i < count; i++) {
        EdzetCardDecorationEntry *e = self.entries[i];
        if (e.width == w && e.height == h && e.radiusTenths == rTenths && e.shadowKind == sk) {
            if (i != 0) {
                [self.entries removeObjectAtIndex:i];
                [self.entries insertObject:e atIndex:0];
            }
            return e;
        }
    }

    EdzetCardDecorationEntry *entry = [[EdzetCardDecorationEntry alloc] init];
    entry.width = w;
    entry.height = h;
    entry.radiusTenths = rTenths;
    entry.shadowKind = sk;
    double effRadius = (double)rTenths / 10.0;

    if (sk != EdzetShadowNone) {
        BOOL elevated = (sk == EdzetShadowElevated);
        double blurRadius = elevated ? 28.0 : 12.0;
        double shadowAlpha = elevated ? 0.42 : 0.25;
        double offsetY = elevated ? -14.0 : -6.0;
        int pad = (int)ceil(blurRadius * 3.0);
        int texW = w + 2 * pad;
        int texH = h + 2 * pad;

        CIFilter *shadowRect = [CIFilter filterWithName:@"CIRoundedRectangleGenerator"];
        [shadowRect setValue:[CIVector vectorWithCGRect:CGRectMake((double)pad, (double)pad, (double)w, (double)h)] forKey:@"inputExtent"];
        [shadowRect setValue:@(effRadius) forKey:@"inputRadius"];
        [shadowRect setValue:[CIColor colorWithRed:0 green:0 blue:0 alpha:shadowAlpha] forKey:@"inputColor"];
        CIImage *shadowCI = shadowRect.outputImage;
        if (shadowCI) {
            CIFilter *blur = [CIFilter filterWithName:@"CIGaussianBlur"];
            [blur setValue:shadowCI forKey:kCIInputImageKey];
            [blur setValue:@(blurRadius) forKey:kCIInputRadiusKey];
            CIImage *blurred = [blur.outputImage imageByCroppingToRect:CGRectMake(0, 0, (double)texW, (double)texH)];
            if (blurred) {
                CVPixelBufferRef pb = edzet_create_metal_pixel_buffer(texW, texH);
                if (pb) {
                    [self.ciContext render:blurred
                           toCVPixelBuffer:pb
                                    bounds:CGRectMake(0, 0, (double)texW, (double)texH)
                                colorSpace:self.colorSpace];
                    entry.shadowPB = pb;
                    entry.shadowImage = [CIImage imageWithCVPixelBuffer:pb];
                    entry.shadowPad = pad;
                    entry.shadowOffsetY = offsetY;
                } else {
                    entry.shadowImage = blurred;
                    entry.shadowPad = pad;
                    entry.shadowOffsetY = offsetY;
                }
            }
        }
    }

    if (rTenths > 0) {
        CIFilter *rr = [CIFilter filterWithName:@"CIRoundedRectangleGenerator"];
        [rr setValue:[CIVector vectorWithCGRect:CGRectMake(0, 0, (double)w, (double)h)] forKey:@"inputExtent"];
        [rr setValue:@(effRadius) forKey:@"inputRadius"];
        [rr setValue:[CIColor colorWithRed:1 green:1 blue:1 alpha:1] forKey:@"inputColor"];
        CIImage *maskCI = rr.outputImage;
        if (maskCI) {
            CVPixelBufferRef pb = edzet_create_metal_pixel_buffer(w, h);
            if (pb) {
                [self.ciContext render:maskCI
                       toCVPixelBuffer:pb
                                bounds:CGRectMake(0, 0, (double)w, (double)h)
                            colorSpace:self.colorSpace];
                entry.maskPB = pb;
                entry.maskImage = [CIImage imageWithCVPixelBuffer:pb];
            } else {
                entry.maskImage = maskCI;
            }
        }
    }

    if (self.entries.count >= self.maxEntries) {
        [self.entries removeLastObject];
    }
    [self.entries insertObject:entry atIndex:0];
    return entry;
}

- (CIImage *)bgWithShadowForBase:(CIImage *)bgImage
                           entry:(EdzetCardDecorationEntry *)entry
                           drawX:(double)drawX
                           drawY:(double)drawY
                            outW:(int)outW
                            outH:(int)outH {
    if (!entry || !entry.shadowImage) {
        return bgImage;
    }
    int ix = (int)llround(drawX);
    int iy = (int)llround(drawY);
    if (self.hasBgShadow &&
        self.bgShadowX == ix &&
        self.bgShadowY == iy &&
        self.bgShadowW == entry.width &&
        self.bgShadowH == entry.height &&
        self.bgShadowRadiusTenths == entry.radiusTenths &&
        self.bgShadowKind == entry.shadowKind &&
        self.bgShadowImage) {
        return self.bgShadowImage;
    }

    CIImage *placedShadow = [entry.shadowImage imageByApplyingTransform:
        CGAffineTransformMakeTranslation(drawX - (double)entry.shadowPad,
                                         drawY + entry.shadowOffsetY - (double)entry.shadowPad)];
    placedShadow = [placedShadow imageByCroppingToRect:CGRectMake(0, 0, (double)outW, (double)outH)];
    CIImage *merged = [placedShadow imageByCompositingOverImage:bgImage];

    if (!self.bgShadowPB) {
        self.bgShadowPB = edzet_create_metal_pixel_buffer(outW, outH);
    }
    if (self.bgShadowPB) {
        [self.ciContext render:merged
               toCVPixelBuffer:self.bgShadowPB
                        bounds:CGRectMake(0, 0, (double)outW, (double)outH)
                    colorSpace:self.colorSpace];
        self.bgShadowImage = [CIImage imageWithCVPixelBuffer:self.bgShadowPB];
        self.hasBgShadow = YES;
        self.bgShadowX = ix;
        self.bgShadowY = iy;
        self.bgShadowW = entry.width;
        self.bgShadowH = entry.height;
        self.bgShadowRadiusTenths = entry.radiusTenths;
        self.bgShadowKind = entry.shadowKind;
        return self.bgShadowImage;
    }
    return merged;
}

@end

static CIImage *edzet_apply_card_decoration(
    CIImage *scaled,
    double drawX,
    double drawY,
    double drawW,
    double drawH,
    double cornerRadius,
    NSString *shadowStyle,
    int outW,
    int outH,
    CIImage *composite,
    CIImage *bgImage,
    EdzetCardDecorationCache *decoCache
) {
    EdzetCardDecorationEntry *entry = [decoCache entryForWidth:drawW
                                                        height:drawH
                                                  cornerRadius:cornerRadius
                                                   shadowStyle:shadowStyle];
    if (entry && entry.shadowImage) {
        if (composite == bgImage) {
            composite = [decoCache bgWithShadowForBase:bgImage
                                                 entry:entry
                                                 drawX:drawX
                                                 drawY:drawY
                                                  outW:outW
                                                  outH:outH];
        } else {
            CIImage *placedShadow = [entry.shadowImage imageByApplyingTransform:
                CGAffineTransformMakeTranslation(drawX - (double)entry.shadowPad,
                                                 drawY + entry.shadowOffsetY - (double)entry.shadowPad)];
            placedShadow = [placedShadow imageByCroppingToRect:CGRectMake(0, 0, (double)outW, (double)outH)];
            composite = [placedShadow imageByCompositingOverImage:composite];
        }
    }

    if (entry && entry.maskImage) {
        CIImage *placedMask = [entry.maskImage imageByApplyingTransform:
            CGAffineTransformMakeTranslation(drawX, drawY)];
        CIFilter *blend = [CIFilter filterWithName:@"CIBlendWithAlphaMask"];
        [blend setValue:scaled forKey:kCIInputImageKey];
        [blend setValue:composite forKey:kCIInputBackgroundImageKey];
        [blend setValue:placedMask forKey:kCIInputMaskImageKey];
        if (blend.outputImage) {
            return [blend.outputImage imageByCroppingToRect:CGRectMake(0, 0, (double)outW, (double)outH)];
        }
    }

    return [scaled imageByCompositingOverImage:composite];
}

static CIImage *edzet_composite_rounded_card(
    CIImage *srcImg,
    CGRect srcExt,
    const double normRectTopLeft[4],
    CGRect destSlotCI,
    BOOL aspectFill,
    BOOL anchorBottom,
    double cornerRadius,
    NSString *shadowStyle,
    int outW,
    int outH,
    CIImage *composite,
    CIImage *bgImage,
    EdzetCardDecorationCache *decoCache
) {
    double srcW = srcExt.size.width;
    double srcH = srcExt.size.height;
    if (srcW <= 1.0 || srcH <= 1.0 || destSlotCI.size.width <= 1.0 || destSlotCI.size.height <= 1.0) {
        return composite;
    }

    // Convert normalized UI top-left rect [x, y, w, h] into CoreImage bottom-left pixel rect.
    double cropX = srcExt.origin.x + normRectTopLeft[0] * srcW;
    double cropW = normRectTopLeft[2] * srcW;
    double cropH = normRectTopLeft[3] * srcH;
    double cropY = srcExt.origin.y + (1.0 - (normRectTopLeft[1] + normRectTopLeft[3])) * srcH;
    if (cropX < srcExt.origin.x) cropX = srcExt.origin.x;
    if (cropY < srcExt.origin.y) cropY = srcExt.origin.y;
    if (cropX + cropW > CGRectGetMaxX(srcExt)) cropW = CGRectGetMaxX(srcExt) - cropX;
    if (cropY + cropH > CGRectGetMaxY(srcExt)) cropH = CGRectGetMaxY(srcExt) - cropY;
    if (cropW <= 1.0 || cropH <= 1.0) {
        return composite;
    }

    CIImage *cropped = [srcImg imageByCroppingToRect:CGRectMake(cropX, cropY, cropW, cropH)];

    double drawW, drawH, drawX, drawY;
    CIImage *scaled = nil;
    if (aspectFill) {
        // Aspect-fill the exact destination card rect (center-cropped horizontally;
        // bottom-anchored for tall chat panes in bottom split card so latest messages stay visible).
        drawW = round(destSlotCI.size.width);
        drawH = round(destSlotCI.size.height);
        drawX = round(destSlotCI.origin.x);
        drawY = round(destSlotCI.origin.y);
        double scale = MAX(drawW / cropW, drawH / cropH);
        double scaledW = cropW * scale;
        double scaledH = cropH * scale;
        double offX = drawX - (scaledW - drawW) * 0.5;
        double offY = anchorBottom ? drawY : (drawY - (scaledH - drawH) * 0.5);
        CGAffineTransform xform = CGAffineTransformMake(scale, 0.0, 0.0, scale, offX - cropX * scale, offY - cropY * scale);
        scaled = [[cropped imageByApplyingTransform:xform] imageByCroppingToRect:CGRectMake(drawX, drawY, drawW, drawH)];
    } else {
        double scale = MIN(destSlotCI.size.width / cropW, destSlotCI.size.height / cropH);
        drawW = round(cropW * scale);
        drawH = round(cropH * scale);
        drawX = round(destSlotCI.origin.x + (destSlotCI.size.width - drawW) * 0.5);
        drawY = round(destSlotCI.origin.y + (destSlotCI.size.height - drawH) * 0.5);
        double sx = drawW / cropW;
        double sy = drawH / cropH;
        CGAffineTransform xform = CGAffineTransformMake(sx, 0.0, 0.0, sy, drawX - cropX * sx, drawY - cropY * sy);
        scaled = [cropped imageByApplyingTransform:xform];
    }

    return edzet_apply_card_decoration(
        scaled, drawX, drawY, drawW, drawH,
        cornerRadius, shadowStyle, outW, outH,
        composite, bgImage, decoCache);
}

static double edzet_clamp01(double v) {
    if (v < 0.0) return 0.0;
    if (v > 1.0) return 1.0;
    return v;
}

static double edzet_ease_out_cubic(double t) {
    t = edzet_clamp01(t);
    double inv = 1.0 - t;
    return 1.0 - inv * inv * inv;
}

static double edzet_ease_in_out_cubic(double t) {
    t = edzet_clamp01(t);
    if (t < 0.5) return 4.0 * t * t * t;
    double p = -2.0 * t + 2.0;
    return 1.0 - (p * p * p) * 0.5;
}

static double edzet_ease_out_back(double t) {
    t = edzet_clamp01(t);
    const double c1 = 1.70158;
    const double c3 = c1 + 1.0;
    double p = t - 1.0;
    return 1.0 + c3 * p * p * p + c1 * p * p;
}

static double edzet_ramp(double t, double start, double end) {
    if (end <= start) return t >= end ? 1.0 : 0.0;
    return edzet_clamp01((t - start) / (end - start));
}

static BOOL edzet_background_is_light(NSDictionary *bgDict) {
    NSArray *colors = [bgDict[@"colors"] isKindOfClass:[NSArray class]] ? bgDict[@"colors"] : nil;
    if (!colors || colors.count == 0) return NO;
    double lumSum = 0.0;
    NSUInteger count = 0;
    for (id item in colors) {
        CGFloat r = 0, g = 0, b = 0, a = 1;
        if (edzet_parse_hex_color(item, &r, &g, &b, &a)) {
            lumSum += 0.2126 * r + 0.7152 * g + 0.0722 * b;
            count++;
        }
    }
    if (count == 0) return NO;
    return (lumSum / (double)count) > 0.62;
}

static void edzet_add_rounded_rect_path(CGContextRef ctx, CGRect rect, CGFloat radius) {
    CGFloat maxR = MIN(rect.size.width, rect.size.height) * 0.5;
    if (radius > maxR) radius = maxR;
    if (radius < 0.0) radius = 0.0;
    CGPathRef path = CGPathCreateWithRoundedRect(rect, radius, radius, NULL);
    CGContextAddPath(ctx, path);
    CGPathRelease(path);
}

// Draws the official Edzet brand mark from build/icons/edzet.svg in top-down
// CG coordinates inside badgeRect, with optional animated emerald glow and
// diagonal chrome sheen progress (-1 disables sheen).
static void edzet_draw_brand_mark(
    CGContextRef ctx,
    CGColorSpaceRef cs,
    CGRect badgeRect,
    CGFloat alpha,
    CGFloat glowStrength,
    CGFloat sheenProgress
) {
    if (alpha <= 0.001 || badgeRect.size.width <= 1.0 || badgeRect.size.height <= 1.0) return;

    CGContextSaveGState(ctx);
    CGContextSetAlpha(ctx, alpha);

    // Map official SVG [100..924] x [100..924] (824x824) into badgeRect.
    CGFloat scale = badgeRect.size.width / 824.0;
    CGContextTranslateCTM(ctx, badgeRect.origin.x - 100.0 * scale, badgeRect.origin.y - 100.0 * scale);
    CGContextScaleCTM(ctx, scale, scale);

    CGRect sq = CGRectMake(100.0, 100.0, 824.0, 824.0);
    CGPathRef badgePath = CGPathCreateWithRoundedRect(sq, 186.0, 186.0, NULL);

    // Soft outer badge drop shadow
    CGContextSaveGState(ctx);
    CGColorRef dropShadow = CGColorCreateGenericRGB(0.0, 0.0, 0.0, 0.36);
    CGContextSetShadowWithColor(ctx, CGSizeMake(0.0, 26.0 * scale), 56.0 * scale, dropShadow);
    CGColorRelease(dropShadow);
    CGContextAddPath(ctx, badgePath);
    CGContextSetRGBFillColor(ctx, 16.0 / 255.0, 33.0 / 255.0, 33.0 / 255.0, 1.0); // #102121
    CGContextFillPath(ctx);
    CGContextRestoreGState(ctx);

    // Clip inner badge artwork cleanly to rounded square
    CGContextSaveGState(ctx);
    CGContextAddPath(ctx, badgePath);
    CGContextClip(ctx);

    // Subtle internal radial depth inside #102121 badge
    {
        CGFloat innerCols[8] = {
            28.0 / 255.0, 60.0 / 255.0, 56.0 / 255.0, 0.55,
            16.0 / 255.0, 33.0 / 255.0, 33.0 / 255.0, 0.0,
        };
        CGFloat innerLocs[2] = {0.0, 1.0};
        CGGradientRef innerGrad = CGGradientCreateWithColorComponents(cs, innerCols, innerLocs, 2);
        CGContextDrawRadialGradient(ctx, innerGrad, CGPointMake(680.0, 290.0), 10.0, CGPointMake(512.0, 512.0), 560.0, 0);
        CGGradientRelease(innerGrad);
    }

    // Build authentic open rounded-rectangle ring path from build/icons/edzet.svg:
    // M552 248 H400 a104 104 0 0 0 -104 104 v320 a104 104 0 0 0 104 104 h224 a104 104 0 0 0 104 -104 V424
    CGMutablePathRef ringPath = CGPathCreateMutable();
    CGPathMoveToPoint(ringPath, NULL, 552.0, 248.0);
    CGPathAddArcToPoint(ringPath, NULL, 296.0, 248.0, 296.0, 352.0, 104.0);
    CGPathAddArcToPoint(ringPath, NULL, 296.0, 776.0, 400.0, 776.0, 104.0);
    CGPathAddArcToPoint(ringPath, NULL, 728.0, 776.0, 728.0, 672.0, 104.0);
    CGPathAddLineToPoint(ringPath, NULL, 728.0, 424.0);

    // Concentric local emerald glow matching edzet.svg (#42ffad)
    if (glowStrength > 0.01) {
        const CGFloat glowWidths[4] = {192.0, 156.0, 128.0, 108.0};
        const CGFloat glowAlphas[4] = {0.06, 0.11, 0.16, 0.20};
        CGContextSetLineCap(ctx, kCGLineCapRound);
        CGContextSetLineJoin(ctx, kCGLineJoinRound);
        for (int g = 0; g < 4; g++) {
            CGContextAddPath(ctx, ringPath);
            CGContextSetLineWidth(ctx, glowWidths[g]);
            CGContextSetRGBStrokeColor(ctx, 66.0 / 255.0, 255.0 / 255.0, 173.0 / 255.0, glowAlphas[g] * glowStrength);
            CGContextStrokePath(ctx);
        }
    }

    // Main ring stroke filled with official linear gradient (#e6ff7a -> #4dffa6 -> #14dcc8)
    CGPathRef strokedRing = CGPathCreateCopyByStrokingPath(
        ringPath, NULL, 94.0, kCGLineCapRound, kCGLineJoinRound, 4.0);
    if (strokedRing) {
        CGContextSaveGState(ctx);
        CGContextAddPath(ctx, strokedRing);
        CGContextClip(ctx);
        CGFloat ringCols[12] = {
            230.0 / 255.0, 255.0 / 255.0, 122.0 / 255.0, 1.0, // #e6ff7a
             77.0 / 255.0, 255.0 / 255.0, 166.0 / 255.0, 1.0, // #4dffa6
             20.0 / 255.0, 220.0 / 255.0, 200.0 / 255.0, 1.0, // #14dcc8
        };
        CGFloat ringLocs[3] = {0.0, 0.45, 1.0};
        CGGradientRef ringGrad = CGGradientCreateWithColorComponents(cs, ringCols, ringLocs, 3);
        CGContextDrawLinearGradient(ctx, ringGrad, CGPointMake(302.0, 242.0), CGPointMake(722.0, 782.0),
                                    kCGGradientDrawsBeforeStartLocation | kCGGradientDrawsAfterEndLocation);
        CGGradientRelease(ringGrad);
        CGContextRestoreGState(ctx);
        CGPathRelease(strokedRing);
    }
    CGPathRelease(ringPath);

    // Glowing Chemical Light dot at (700, 276), r=52 (#f3ffb0) with #e6ff7a halo
    {
        CGPoint dotCenter = CGPointMake(700.0, 276.0);
        if (glowStrength > 0.01) {
            CGFloat dotHaloCols[8] = {
                230.0 / 255.0, 255.0 / 255.0, 122.0 / 255.0, 0.52 * glowStrength,
                230.0 / 255.0, 255.0 / 255.0, 122.0 / 255.0, 0.0,
            };
            CGFloat dotHaloLocs[2] = {0.0, 1.0};
            CGGradientRef dotHalo = CGGradientCreateWithColorComponents(cs, dotHaloCols, dotHaloLocs, 2);
            CGContextDrawRadialGradient(ctx, dotHalo, dotCenter, 12.0, dotCenter, 128.0, 0);
            CGGradientRelease(dotHalo);
        }
        CGContextSetRGBFillColor(ctx, 243.0 / 255.0, 255.0 / 255.0, 176.0 / 255.0, 1.0); // #f3ffb0
        CGContextFillEllipseInRect(ctx, CGRectMake(700.0 - 52.0, 276.0 - 52.0, 104.0, 104.0));
    }

    // Optional animated diagonal metallic brushed-chrome sheen sweep (spotlight-glow)
    if (sheenProgress >= 0.0 && sheenProgress <= 1.0) {
        CGContextSaveGState(ctx);
        CGFloat sweepX = -220.0 + sheenProgress * 1460.0;
        CGContextTranslateCTM(ctx, sweepX, 512.0);
        CGContextRotateCTM(ctx, -0.42);
        CGFloat sheenCols[12] = {
            1.0, 1.0, 1.0, 0.0,
            1.0, 1.0, 1.0, 0.28,
            1.0, 1.0, 1.0, 0.0,
        };
        CGFloat sheenLocs[3] = {0.0, 0.5, 1.0};
        CGGradientRef sheenGrad = CGGradientCreateWithColorComponents(cs, sheenCols, sheenLocs, 3);
        CGContextDrawLinearGradient(ctx, sheenGrad, CGPointMake(-140.0, 0.0), CGPointMake(140.0, 0.0), 0);
        CGGradientRelease(sheenGrad);
        CGContextRestoreGState(ctx);
    }

    CGContextRestoreGState(ctx); // end badge clip

    // Subtle crisp emerald rim stroke on the badge
    CGContextAddPath(ctx, badgePath);
    CGContextSetLineWidth(ctx, 10.0);
    CGContextSetRGBStrokeColor(ctx, 77.0 / 255.0, 255.0 / 255.0, 166.0 / 255.0, 0.22);
    CGContextStrokePath(ctx);

    CGPathRelease(badgePath);
    CGContextRestoreGState(ctx);
}

static CTLineRef edzet_create_text_line(
    NSString *text,
    CGFloat fontSize,
    BOOL semibold,
    CGFloat kern,
    CGFloat r, CGFloat g, CGFloat b, CGFloat a,
    CGFloat *outWidth,
    CGFloat *outAscent,
    CGFloat *outDescent
) {
    if (!text || text.length == 0) return NULL;
    CTFontRef font = NULL;
    CTFontUIFontType uiType = semibold ? kCTFontUIFontEmphasizedSystem : kCTFontUIFontSystem;
    font = CTFontCreateUIFontForLanguage(uiType, fontSize, NULL);
    if (!font) {
        font = CTFontCreateWithName(semibold ? CFSTR("HelveticaNeue-Medium") : CFSTR("HelveticaNeue"), fontSize, NULL);
    }
    CGColorRef color = CGColorCreateGenericRGB(r, g, b, a);
    NSMutableDictionary *attrs = [NSMutableDictionary dictionaryWithObjectsAndKeys:
        (__bridge id)font, (NSString *)kCTFontAttributeName,
        (__bridge id)color, (NSString *)kCTForegroundColorAttributeName,
        nil];
    if (fabs(kern) > 0.001) {
        attrs[(NSString *)kCTKernAttributeName] = @(kern);
    }
    CFAttributedStringRef attrStr = CFAttributedStringCreate(
        kCFAllocatorDefault, (__bridge CFStringRef)text, (__bridge CFDictionaryRef)attrs);
    CTLineRef line = CTLineCreateWithAttributedString(attrStr);
    CFRelease(attrStr);
    CGColorRelease(color);
    CFRelease(font);

    if (line) {
        CGFloat asc = 0, desc = 0, lead = 0;
        double w = CTLineGetTypographicBounds(line, &asc, &desc, &lead);
        if (outWidth) *outWidth = (CGFloat)w;
        if (outAscent) *outAscent = asc;
        if (outDescent) *outDescent = desc;
    }
    return line;
}

static void edzet_draw_ct_line_topdown(CGContextRef ctx, CTLineRef line, CGFloat x, CGFloat baselineY) {
    if (!line) return;
    CGContextSaveGState(ctx);
    CGContextSetTextMatrix(ctx, CGAffineTransformMakeScale(1.0, -1.0));
    CGContextSetTextPosition(ctx, x, baselineY);
    CTLineDraw(line, ctx);
    CGContextRestoreGState(ctx);
}

// Renders one animated 60fps "Made with Edzet" end card frame at normalized
// progress t in [0..1] across all 5 variants and 3 theme modes.
static CIImage *edzet_render_outro_frame(
    NSDictionary *outroSpec,
    NSDictionary *bgSpec,
    CIImage *bgImage,
    int outW,
    int outH,
    double t
) {
    NSString *variant = [outroSpec[@"variant"] isKindOfClass:[NSString class]] ? outroSpec[@"variant"] : @"emerald-bloom";
    NSString *theme = [outroSpec[@"theme"] isKindOfClass:[NSString class]] ? outroSpec[@"theme"] : @"backdrop";
    NSString *title = [outroSpec[@"title"] isKindOfClass:[NSString class]] && [outroSpec[@"title"] length] > 0
        ? outroSpec[@"title"] : @"Made with Edzet";
    NSString *subtitle = [outroSpec[@"subtitle"] isKindOfClass:[NSString class]] ? outroSpec[@"subtitle"] : @"";
    BOOL hasSubtitle = subtitle.length > 0;
    BOOL isPortrait = outH > outW;
    double minDim = (double)MIN(outW, outH);

    // Resolve foreground palette based on theme + backdrop luminance.
    BOOL isLightTheme = [theme isEqualToString:@"light"] ||
        ([theme isEqualToString:@"backdrop"] && edzet_background_is_light(bgSpec));
    if ([variant isEqualToString:@"spotlight-glow"] && ![theme isEqualToString:@"light"]) {
        isLightTheme = NO;
    }
    BOOL opaqueSurface = [theme isEqualToString:@"light"] || [theme isEqualToString:@"dark"] ||
        [variant isEqualToString:@"spotlight-glow"];

    CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef ctx = CGBitmapContextCreate(
        NULL, (size_t)outW, (size_t)outH, 8, (size_t)outW * 4, cs,
        kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
    if (!ctx) {
        CGColorSpaceRelease(cs);
        return bgImage;
    }

    // Flip to intuitive top-down coordinates matching SVG & UI layout.
    CGContextTranslateCTM(ctx, 0.0, (CGFloat)outH);
    CGContextScaleCTM(ctx, 1.0, -1.0);
    CGContextSetAllowsAntialiasing(ctx, true);
    CGContextSetShouldAntialias(ctx, true);
    CGContextSetShouldSmoothFonts(ctx, true);

    CGFloat cx = (CGFloat)outW * 0.5;
    CGFloat cy = (CGFloat)outH * 0.5;

    // 1. Optional opaque editorial/obsidian surface for light/dark themes or spotlight-glow.
    if (opaqueSurface) {
        if ([variant isEqualToString:@"spotlight-glow"] && ![theme isEqualToString:@"light"]) {
            CGFloat cols[8] = {
                12.0 / 255.0, 24.0 / 255.0, 24.0 / 255.0, 1.0,
                 5.0 / 255.0,  9.0 / 255.0, 10.0 / 255.0, 1.0,
            };
            CGFloat locs[2] = {0.0, 1.0};
            CGGradientRef g = CGGradientCreateWithColorComponents(cs, cols, locs, 2);
            CGContextDrawRadialGradient(ctx, g, CGPointMake(cx, cy * 0.92), 10.0, CGPointMake(cx, cy), (CGFloat)MAX(outW, outH) * 0.78,
                                        kCGGradientDrawsBeforeStartLocation | kCGGradientDrawsAfterEndLocation);
            CGGradientRelease(g);
        } else if (isLightTheme) {
            CGFloat cols[8] = {
                248.0 / 255.0, 250.0 / 255.0, 249.0 / 255.0, 1.0,
                235.0 / 255.0, 241.0 / 255.0, 238.0 / 255.0, 1.0,
            };
            CGFloat locs[2] = {0.0, 1.0};
            CGGradientRef g = CGGradientCreateWithColorComponents(cs, cols, locs, 2);
            CGContextDrawLinearGradient(ctx, g, CGPointMake(0, 0), CGPointMake(outW, outH), 0);
            CGGradientRelease(g);
        } else {
            CGFloat cols[8] = {
                14.0 / 255.0, 24.0 / 255.0, 24.0 / 255.0, 1.0,
                 7.0 / 255.0, 12.0 / 255.0, 13.0 / 255.0, 1.0,
            };
            CGFloat locs[2] = {0.0, 1.0};
            CGGradientRef g = CGGradientCreateWithColorComponents(cs, cols, locs, 2);
            CGContextDrawLinearGradient(ctx, g, CGPointMake(0, 0), CGPointMake(outW, outH), 0);
            CGGradientRelease(g);
        }
    }

    CGFloat inkR = isLightTheme ? (14.0 / 255.0) : (244.0 / 255.0);
    CGFloat inkG = isLightTheme ? (28.0 / 255.0) : (250.0 / 255.0);
    CGFloat inkB = isLightTheme ? (27.0 / 255.0) : (248.0 / 255.0);
    CGFloat mutR = isLightTheme ? (76.0 / 255.0) : (156.0 / 255.0);
    CGFloat mutG = isLightTheme ? (98.0 / 255.0) : (182.0 / 255.0);
    CGFloat mutB = isLightTheme ? (95.0 / 255.0) : (176.0 / 255.0);

    // Subtle breathing glow pulse after settle
    double pulse = 0.88 + 0.12 * sin(t * M_PI * 2.0);
    CGFloat titleFontSize = (CGFloat)round(minDim * (isPortrait ? 0.056 : 0.052));
    CGFloat subFontSize = (CGFloat)round(minDim * (isPortrait ? 0.030 : 0.027));
    if (titleFontSize < 18.0) titleFontSize = 18.0;
    if (subFontSize < 12.0) subFontSize = 12.0;

    if ([variant isEqualToString:@"minimal-stamp"]) {
        // Variant 2: Clean editorial stamp — matte card on backdrop, kinetic stamp logo + tracked wordmark.
        double stampT = edzet_ease_out_cubic(edzet_ramp(t, 0.0, 0.28));
        double textT = edzet_ease_out_cubic(edzet_ramp(t, 0.18, 0.48));
        double subT = edzet_ease_out_cubic(edzet_ramp(t, 0.30, 0.58));

        if (!opaqueSurface) {
            CGFloat cardW = MIN((CGFloat)outW * 0.84, (CGFloat)minDim * (isPortrait ? 0.82 : 0.72));
            CGFloat cardH = (CGFloat)minDim * (isPortrait ? 0.48 : 0.46);
            CGRect cardRect = CGRectMake(cx - cardW * 0.5, cy - cardH * 0.5, cardW, cardH);
            CGContextSaveGState(ctx);
            CGContextSetAlpha(ctx, edzet_ease_out_cubic(edzet_ramp(t, 0.0, 0.20)));
            edzet_add_rounded_rect_path(ctx, cardRect, 28.0);
            if (isLightTheme) {
                CGContextSetRGBFillColor(ctx, 250.0 / 255.0, 251.0 / 255.0, 250.0 / 255.0, 0.94);
            } else {
                CGContextSetRGBFillColor(ctx, 13.0 / 255.0, 22.0 / 255.0, 22.0 / 255.0, 0.90);
            }
            CGContextFillPath(ctx);
            edzet_add_rounded_rect_path(ctx, cardRect, 28.0);
            CGContextSetLineWidth(ctx, 1.5);
            CGContextSetRGBStrokeColor(ctx, inkR, inkG, inkB, 0.12);
            CGContextStrokePath(ctx);
            CGContextRestoreGState(ctx);
        }

        CGFloat baseBadge = (CGFloat)round(minDim * 0.155);
        CGFloat stampScale = 1.24 - 0.24 * stampT;
        CGFloat bSize = baseBadge * stampScale;
        CGFloat badgeCY = cy - (hasSubtitle ? minDim * 0.08 : minDim * 0.05);
        edzet_draw_brand_mark(ctx, cs, CGRectMake(cx - bSize * 0.5, badgeCY - bSize * 0.5, bSize, bSize),
                              stampT, 0.75 * stampT, -1.0);

        CGFloat tw = 0, ta = 0, td = 0;
        CTLineRef titleLine = edzet_create_text_line(title, titleFontSize * 0.94, YES, titleFontSize * 0.04,
                                                     inkR, inkG, inkB, textT, &tw, &ta, &td);
        if (titleLine) {
            CGFloat ty = badgeCY + baseBadge * 0.5 + minDim * 0.068 + (1.0 - textT) * 14.0;
            edzet_draw_ct_line_topdown(ctx, titleLine, cx - tw * 0.5, ty);
            CFRelease(titleLine);
            if (hasSubtitle) {
                CGFloat sw = 0, sa = 0, sd = 0;
                CTLineRef subLine = edzet_create_text_line(subtitle, subFontSize, NO, subFontSize * 0.08,
                                                           mutR, mutG, mutB, subT, &sw, &sa, &sd);
                if (subLine) {
                    edzet_draw_ct_line_topdown(ctx, subLine, cx - sw * 0.5, ty + subFontSize * 1.55);
                    CFRelease(subLine);
                }
            }
        }

    } else if ([variant isEqualToString:@"split-reveal"]) {
        // Variant 3: Center split reveal — horizontal in landscape/square, vertical stacked in 9:16 portrait.
        double openT = edzet_ease_out_cubic(edzet_ramp(t, 0.04, 0.36));
        double splitT = edzet_ease_in_out_cubic(edzet_ramp(t, 0.14, 0.52));
        double textT = edzet_ease_out_cubic(edzet_ramp(t, 0.24, 0.56));
        double subT = edzet_ease_out_cubic(edzet_ramp(t, 0.34, 0.64));

        // Soft emerald ambient bloom behind center
        {
            CGFloat glowR = (CGFloat)minDim * 0.42 * (0.7 + 0.3 * splitT);
            CGFloat gCols[8] = {
                77.0 / 255.0, 255.0 / 255.0, 166.0 / 255.0, (isLightTheme ? 0.10 : 0.16) * openT * pulse,
                20.0 / 255.0, 220.0 / 255.0, 200.0 / 255.0, 0.0,
            };
            CGFloat gLocs[2] = {0.0, 1.0};
            CGGradientRef g = CGGradientCreateWithColorComponents(cs, gCols, gLocs, 2);
            CGContextDrawRadialGradient(ctx, g, CGPointMake(cx, cy), 4.0, CGPointMake(cx, cy), glowR, 0);
            CGGradientRelease(g);
        }

        CGFloat badgeSize = (CGFloat)round(minDim * (isPortrait ? 0.175 : 0.165));
        CGFloat tw = 0, ta = 0, td = 0;
        CTLineRef titleLine = edzet_create_text_line(title, titleFontSize, YES, -titleFontSize * 0.015,
                                                     inkR, inkG, inkB, textT, &tw, &ta, &td);
        CGFloat sw = 0, sa = 0, sd = 0;
        CTLineRef subLine = hasSubtitle
            ? edzet_create_text_line(subtitle, subFontSize, NO, subFontSize * 0.03,
                                     mutR, mutG, mutB, subT, &sw, &sa, &sd)
            : NULL;

        if (isPortrait) {
            // Vertical stacked split for 9:16
            CGFloat logoOffsetY = -minDim * 0.095 * splitT;
            CGFloat bScale = 0.84 + 0.16 * openT;
            CGFloat bs = badgeSize * bScale;
            edzet_draw_brand_mark(ctx, cs, CGRectMake(cx - bs * 0.5, cy + logoOffsetY - bs * 0.5, bs, bs),
                                  openT, 0.95 * pulse, -1.0);
            CGFloat textY = cy + minDim * 0.085 * splitT + (1.0 - textT) * 16.0;
            if (titleLine) {
                edzet_draw_ct_line_topdown(ctx, titleLine, cx - tw * 0.5, textY);
            }
            if (subLine) {
                edzet_draw_ct_line_topdown(ctx, subLine, cx - sw * 0.5, textY + subFontSize * 1.5);
            }
        } else {
            // Horizontal split from center
            CGFloat textBlockW = MAX(tw, sw);
            CGFloat gap = minDim * 0.048;
            CGFloat totalW = badgeSize + gap + textBlockW;
            CGFloat finalBadgeX = cx - totalW * 0.5;
            CGFloat badgeX = (cx - badgeSize * 0.5) + (finalBadgeX - (cx - badgeSize * 0.5)) * splitT;
            CGFloat bScale = 0.86 + 0.14 * openT;
            CGFloat bs = badgeSize * bScale;
            edzet_draw_brand_mark(ctx, cs,
                                  CGRectMake(badgeX + (badgeSize - bs) * 0.5, cy - bs * 0.5, bs, bs),
                                  openT, 0.95 * pulse, -1.0);

            CGFloat textX = finalBadgeX + badgeSize + gap - (1.0 - splitT) * 28.0;
            CGFloat titleBaselineY = hasSubtitle ? (cy - subFontSize * 0.25) : (cy + ta * 0.35);
            if (titleLine) {
                edzet_draw_ct_line_topdown(ctx, titleLine, textX, titleBaselineY);
            }
            if (subLine) {
                edzet_draw_ct_line_topdown(ctx, subLine, textX, titleBaselineY + subFontSize * 1.5);
            }
        }
        if (titleLine) CFRelease(titleLine);
        if (subLine) CFRelease(subLine);

    } else if ([variant isEqualToString:@"spotlight-glow"]) {
        // Variant 4: Deep obsidian studio + soft emerald rim halo + sweeping brushed-chrome sheen across mark.
        double markT = edzet_ease_out_back(edzet_ramp(t, 0.0, 0.34));
        double markAlpha = edzet_ease_out_cubic(edzet_ramp(t, 0.0, 0.20));
        double textT = edzet_ease_out_cubic(edzet_ramp(t, 0.20, 0.50));
        double subT = edzet_ease_out_cubic(edzet_ramp(t, 0.32, 0.62));
        double sheenT = (t >= 0.20 && t <= 0.82) ? edzet_ease_in_out_cubic((t - 0.20) / 0.62) : -1.0;

        CGFloat badgeCY = cy - (hasSubtitle ? minDim * 0.075 : minDim * 0.045);

        // Soft top studio spotlight cone + emerald rim halo
        {
            CGFloat haloR = (CGFloat)minDim * 0.36 * (0.75 + 0.25 * markAlpha);
            CGFloat hCols[12] = {
                230.0 / 255.0, 255.0 / 255.0, 122.0 / 255.0, 0.14 * markAlpha * pulse,
                 77.0 / 255.0, 255.0 / 255.0, 166.0 / 255.0, 0.18 * markAlpha * pulse,
                 20.0 / 255.0, 220.0 / 255.0, 200.0 / 255.0, 0.0,
            };
            CGFloat hLocs[3] = {0.0, 0.45, 1.0};
            CGGradientRef hg = CGGradientCreateWithColorComponents(cs, hCols, hLocs, 3);
            CGContextDrawRadialGradient(ctx, hg, CGPointMake(cx, badgeCY), 8.0, CGPointMake(cx, badgeCY), haloR, 0);
            CGGradientRelease(hg);
        }

        CGFloat baseBadge = (CGFloat)round(minDim * 0.19);
        CGFloat bSize = baseBadge * (0.76 + 0.24 * markT);
        edzet_draw_brand_mark(ctx, cs, CGRectMake(cx - bSize * 0.5, badgeCY - bSize * 0.5, bSize, bSize),
                              markAlpha, 1.15 * pulse, sheenT);

        CGFloat tw = 0, ta = 0, td = 0;
        CTLineRef titleLine = edzet_create_text_line(title, titleFontSize, YES, -titleFontSize * 0.015,
                                                     inkR, inkG, inkB, textT, &tw, &ta, &td);
        if (titleLine) {
            CGFloat ty = badgeCY + baseBadge * 0.5 + minDim * 0.072 + (1.0 - textT) * 16.0;
            edzet_draw_ct_line_topdown(ctx, titleLine, cx - tw * 0.5, ty);
            CFRelease(titleLine);
            if (hasSubtitle) {
                CGFloat sw = 0, sa = 0, sd = 0;
                CTLineRef subLine = edzet_create_text_line(subtitle, subFontSize, NO, subFontSize * 0.04,
                                                           124.0 / 255.0, 224.0 / 255.0, 192.0 / 255.0, subT * 0.92, &sw, &sa, &sd);
                if (subLine) {
                    edzet_draw_ct_line_topdown(ctx, subLine, cx - sw * 0.5, ty + subFontSize * 1.55);
                    CFRelease(subLine);
                }
            }
        }

    } else if ([variant isEqualToString:@"glass-pill"]) {
        // Variant 5: Translucent frosted-glass capsule pill springing up over the video backdrop.
        double springT = edzet_ease_out_back(edzet_ramp(t, 0.04, 0.42));
        double fadeT = edzet_ease_out_cubic(edzet_ramp(t, 0.0, 0.24));
        double textT = edzet_ease_out_cubic(edzet_ramp(t, 0.16, 0.46));

        CGFloat pillTitleSize = titleFontSize * (isPortrait ? 0.80 : 0.86);
        CGFloat pillSubSize = subFontSize * (isPortrait ? 0.86 : 0.92);
        CGFloat tw = 0, ta = 0, td = 0;
        CTLineRef titleLine = edzet_create_text_line(title, pillTitleSize, YES, -pillTitleSize * 0.01,
                                                     inkR, inkG, inkB, textT, &tw, &ta, &td);
        CGFloat sw = 0, sa = 0, sd = 0;
        CTLineRef subLine = hasSubtitle
            ? edzet_create_text_line(subtitle, pillSubSize, NO, pillSubSize * 0.02,
                                     mutR, mutG, mutB, textT * 0.92, &sw, &sa, &sd)
            : NULL;

        CGFloat badgeSize = (CGFloat)round(minDim * (isPortrait ? 0.105 : 0.095));
        CGFloat padX = (CGFloat)round(minDim * 0.042);
        CGFloat padY = (CGFloat)round(minDim * 0.028);
        CGFloat gap = (CGFloat)round(minDim * 0.028);
        CGFloat textW = MAX(tw, sw);
        CGFloat pillW = MIN((CGFloat)outW * 0.88, padX * 2.0 + badgeSize + gap + textW + 8.0);
        CGFloat pillH = MAX(badgeSize + padY * 2.0, (hasSubtitle ? (pillTitleSize + pillSubSize * 1.65) : pillTitleSize) + padY * 2.2);

        CGFloat slideY = (1.0 - springT) * (minDim * 0.075);
        CGFloat pillScale = 0.90 + 0.10 * springT;
        CGContextSaveGState(ctx);
        CGContextTranslateCTM(ctx, cx, cy + slideY);
        CGContextScaleCTM(ctx, pillScale, pillScale);
        CGContextTranslateCTM(ctx, -cx, -cy);

        CGRect pillRect = CGRectMake(cx - pillW * 0.5, cy - pillH * 0.5, pillW, pillH);
        CGFloat pillRadius = pillH * 0.5;

        // Soft floating elevation shadow
        CGContextSaveGState(ctx);
        CGColorRef sh = CGColorCreateGenericRGB(0.0, 0.0, 0.0, isLightTheme ? 0.16 : 0.42);
        CGContextSetShadowWithColor(ctx, CGSizeMake(0.0, 18.0), 42.0, sh);
        CGColorRelease(sh);
        edzet_add_rounded_rect_path(ctx, pillRect, pillRadius);
        if (isLightTheme) {
            CGContextSetRGBFillColor(ctx, 255.0 / 255.0, 255.0 / 255.0, 255.0 / 255.0, 0.86 * fadeT);
        } else {
            CGContextSetRGBFillColor(ctx, 16.0 / 255.0, 31.0 / 255.0, 32.0 / 255.0, 0.78 * fadeT);
        }
        CGContextFillPath(ctx);
        CGContextRestoreGState(ctx);

        // Subtle glass specular top sheen & border highlight
        edzet_add_rounded_rect_path(ctx, pillRect, pillRadius);
        CGContextSetLineWidth(ctx, 1.75);
        if (isLightTheme) {
            CGContextSetRGBStrokeColor(ctx, 16.0 / 255.0, 33.0 / 255.0, 33.0 / 255.0, 0.14 * fadeT);
        } else {
            CGContextSetRGBStrokeColor(ctx, 145.0 / 255.0, 255.0 / 255.0, 212.0 / 255.0, 0.28 * fadeT);
        }
        CGContextStrokePath(ctx);

        CGFloat badgeX = pillRect.origin.x + padX;
        edzet_draw_brand_mark(ctx, cs, CGRectMake(badgeX, cy - badgeSize * 0.5, badgeSize, badgeSize),
                              fadeT, 0.85 * pulse, -1.0);

        CGFloat textX = badgeX + badgeSize + gap;
        CGFloat titleBaseY = hasSubtitle ? (cy - pillSubSize * 0.22) : (cy + ta * 0.34);
        if (titleLine) {
            edzet_draw_ct_line_topdown(ctx, titleLine, textX, titleBaseY);
        }
        if (subLine) {
            edzet_draw_ct_line_topdown(ctx, subLine, textX, titleBaseY + pillSubSize * 1.45);
        }

        CGContextRestoreGState(ctx);
        if (titleLine) CFRelease(titleLine);
        if (subLine) CFRelease(subLine);

    } else {
        // Variant 1 (default): "emerald-bloom" — Chemical Light radial bloom + spring badge + staggered text rise.
        double bloomT = edzet_ease_out_cubic(edzet_ramp(t, 0.0, 0.52));
        double markSpring = edzet_ease_out_back(edzet_ramp(t, 0.02, 0.38));
        double markAlpha = edzet_ease_out_cubic(edzet_ramp(t, 0.0, 0.20));
        double textT = edzet_ease_out_cubic(edzet_ramp(t, 0.16, 0.46));
        double subT = edzet_ease_out_cubic(edzet_ramp(t, 0.28, 0.58));

        CGFloat badgeCY = cy - (hasSubtitle ? minDim * 0.08 : minDim * 0.05);

        // Soft Chemical Light emerald radial bloom expanding behind the mark
        {
            CGFloat maxR = (CGFloat)minDim * (0.28 + 0.34 * bloomT);
            CGFloat bloomA = (isLightTheme ? 0.18 : 0.28) * bloomT * pulse;
            CGFloat bCols[12] = {
                230.0 / 255.0, 255.0 / 255.0, 122.0 / 255.0, bloomA * 0.65,
                 77.0 / 255.0, 255.0 / 255.0, 166.0 / 255.0, bloomA,
                 20.0 / 255.0, 220.0 / 255.0, 200.0 / 255.0, 0.0,
            };
            CGFloat bLocs[3] = {0.0, 0.42, 1.0};
            CGGradientRef bg = CGGradientCreateWithColorComponents(cs, bCols, bLocs, 3);
            CGContextDrawRadialGradient(ctx, bg, CGPointMake(cx, badgeCY), 6.0, CGPointMake(cx, badgeCY), maxR, 0);
            CGGradientRelease(bg);
        }

        CGFloat baseBadge = (CGFloat)round(minDim * 0.185);
        CGFloat bSize = baseBadge * (0.68 + 0.32 * markSpring);
        edzet_draw_brand_mark(ctx, cs, CGRectMake(cx - bSize * 0.5, badgeCY - bSize * 0.5, bSize, bSize),
                              markAlpha, 1.05 * pulse, -1.0);

        CGFloat tw = 0, ta = 0, td = 0;
        CTLineRef titleLine = edzet_create_text_line(title, titleFontSize, YES, -titleFontSize * 0.015,
                                                     inkR, inkG, inkB, textT, &tw, &ta, &td);
        if (titleLine) {
            CGFloat ty = badgeCY + baseBadge * 0.5 + minDim * 0.074 + (1.0 - textT) * 20.0;
            edzet_draw_ct_line_topdown(ctx, titleLine, cx - tw * 0.5, ty);
            CFRelease(titleLine);
            if (hasSubtitle) {
                CGFloat sw = 0, sa = 0, sd = 0;
                CTLineRef subLine = edzet_create_text_line(subtitle, subFontSize, NO, subFontSize * 0.04,
                                                           mutR, mutG, mutB, subT, &sw, &sa, &sd);
                if (subLine) {
                    edzet_draw_ct_line_topdown(ctx, subLine, cx - sw * 0.5, ty + subFontSize * 1.55 + (1.0 - subT) * 12.0);
                    CFRelease(subLine);
                }
            }
        }
    }

    CGImageRef cgCard = CGBitmapContextCreateImage(ctx);
    CGContextRelease(ctx);
    CGColorSpaceRelease(cs);

    if (!cgCard) {
        return bgImage;
    }
    CIImage *cardCI = [[CIImage imageWithCGImage:cgCard] imageByCroppingToRect:CGRectMake(0, 0, outW, outH)];
    CGImageRelease(cgCard);

    if (opaqueSurface) {
        return cardCI;
    }
    return [cardCI imageByCompositingOverImage:bgImage];
}

static NSData *edzet_read_audio_track_pcm(AVAsset *asset, AVAssetTrack *track) {
    NSError *err = nil;
    AVAssetReader *reader = [AVAssetReader assetReaderWithAsset:asset error:&err];
    if (err || !reader) return nil;
    NSDictionary *outSettings = @{
        AVFormatIDKey: @(kAudioFormatLinearPCM),
        AVSampleRateKey: @(48000),
        AVNumberOfChannelsKey: @(2),
        AVLinearPCMBitDepthKey: @(32),
        AVLinearPCMIsFloatKey: @(YES),
        AVLinearPCMIsBigEndianKey: @(NO),
        AVLinearPCMIsNonInterleaved: @(NO),
    };
    AVAssetReaderTrackOutput *output = [AVAssetReaderTrackOutput assetReaderTrackOutputWithTrack:track outputSettings:outSettings];
    output.alwaysCopiesSampleData = NO;
    if (![reader canAddOutput:output]) return nil;
    [reader addOutput:output];
    if (![reader startReading]) return nil;

    NSMutableData *pcm = [NSMutableData data];
    while (reader.status == AVAssetReaderStatusReading) {
        CMSampleBufferRef sb = [output copyNextSampleBuffer];
        if (!sb) break;
        CMBlockBufferRef bb = CMSampleBufferGetDataBuffer(sb);
        if (bb) {
            size_t totalLen = CMBlockBufferGetDataLength(bb);
            if (totalLen > 0) {
                NSUInteger oldLen = pcm.length;
                [pcm increaseLengthBy:totalLen];
                if (CMBlockBufferCopyDataBytes(bb, 0, totalLen, (uint8_t *)pcm.mutableBytes + oldLen) != kCMBlockBufferNoErr) {
                    pcm.length = oldLen;
                }
            }
        }
        CFRelease(sb);
    }
    return pcm;
}

int edzet_recorder_export_take(uint64_t exportID, const char *specJSON, EdzetExportResult *out, char **errOut) {
    if (!specJSON || !out) {
        edzet_set_err(errOut, @"invalid export request");
        return -1;
    }
    memset(out, 0, sizeof(*out));

    @autoreleasepool {
        NSData *jsonData = [NSData dataWithBytes:specJSON length:strlen(specJSON)];
        NSError *jsonErr = nil;
        NSDictionary *spec = [NSJSONSerialization JSONObjectWithData:jsonData options:0 error:&jsonErr];
        if (jsonErr || ![spec isKindOfClass:[NSDictionary class]]) {
            edzet_set_err(errOut, @"failed to parse export spec JSON");
            return -1;
        }

        NSString *rawMovPath = spec[@"rawMovPath"];
        NSString *outputPath = spec[@"outputPath"];
        NSString *quality = spec[@"quality"] ?: @"balanced";
        NSString *codecStr = [spec[@"codec"] isKindOfClass:[NSString class]] ? spec[@"codec"] : @"h264";
        int targetVideoKbps = [spec[@"targetVideoKbps"] intValue];
        NSNumber *includeAudioNum = [spec[@"includeAudio"] isKindOfClass:[NSNumber class]] ? spec[@"includeAudio"] : nil;
        BOOL includeAudio = (includeAudioNum == nil) ? YES : [includeAudioNum boolValue];
        NSArray<NSString *> *audioTrackRoles = [spec[@"audioTracks"] isKindOfClass:[NSArray class]] ? spec[@"audioTracks"] : nil;
        NSDictionary *cuts = spec[@"cuts"];
        NSDictionary *plan = spec[@"plan"];
        NSDictionary *canvas = cuts[@"canvas"];
        NSDictionary *audioSpec = cuts[@"audio"];

        int outW = [plan[@"outWidth"] intValue];
        int outH = [plan[@"outHeight"] intValue];
        int fps = [plan[@"fps"] intValue];
        int64_t totalOutMs = [plan[@"totalOutMs"] longLongValue];
        NSArray<NSDictionary *> *segments = [plan[@"segments"] isKindOfClass:[NSArray class]] ? plan[@"segments"] : nil;
        NSArray<NSDictionary *> *camera = [plan[@"camera"] isKindOfClass:[NSArray class]] ? plan[@"camera"] : nil;
        NSDictionary *outroSpec = [plan[@"outro"] isKindOfClass:[NSDictionary class]] ? plan[@"outro"] : nil;
        if (!outroSpec && [canvas[@"outro"] isKindOfClass:[NSDictionary class]] && [canvas[@"outro"][@"enabled"] boolValue]) {
            outroSpec = canvas[@"outro"];
        }
        BOOL outroEnabled = outroSpec && [outroSpec[@"enabled"] boolValue];
        int64_t outroDurationMs = [plan[@"outroDurationMs"] longLongValue];
        if (outroEnabled) {
            if (outroDurationMs <= 0) {
                outroDurationMs = [outroSpec[@"durationMs"] longLongValue];
            }
            if (outroDurationMs <= 0) outroDurationMs = 2400;
            if (outroDurationMs < 1500) outroDurationMs = 1500;
            if (outroDurationMs > 4000) outroDurationMs = 4000;
        } else {
            outroDurationMs = 0;
        }

        if (outW <= 0) outW = 1920;
        if (outH <= 0) outH = 1080;
        outW = (outW / 2) * 2;
        outH = (outH / 2) * 2;
        if (fps <= 0) fps = 30;
        if (!segments || segments.count == 0 || totalOutMs <= 0) {
            edzet_set_err(errOut, @"export plan has no output segments");
            return -1;
        }
        int64_t contentOutMs = [segments.lastObject[@"outEndMs"] longLongValue];
        if (contentOutMs <= 0) {
            contentOutMs = totalOutMs - outroDurationMs;
        }
        if (contentOutMs < 0) contentOutMs = 0;
        if (totalOutMs < contentOutMs + outroDurationMs) {
            totalOutMs = contentOutMs + outroDurationMs;
        }

        NSURL *rawURL = [NSURL fileURLWithPath:rawMovPath];
        AVURLAsset *asset = [AVURLAsset URLAssetWithURL:rawURL options:@{AVURLAssetPreferPreciseDurationAndTimingKey: @(YES)}];
        NSArray<AVAssetTrack *> *videoTracks = [asset tracksWithMediaType:AVMediaTypeVideo];
        if (videoTracks.count == 0) {
            edzet_set_err(errOut, @"raw.mov has no video track");
            return -1;
        }
        AVAssetTrack *videoTrack = videoTracks.firstObject;
        NSArray<AVAssetTrack *> *audioTracks = [asset tracksWithMediaType:AVMediaTypeAudio];

        // Pre-read audio tracks into PCM float32 stereo 48kHz buffers
        NSMutableArray<NSData *> *audioPCMTracks = [NSMutableArray array];
        if (includeAudio) {
            for (AVAssetTrack *at in audioTracks) {
                NSData *pcm = edzet_read_audio_track_pcm(asset, at);
                if (pcm && pcm.length > 0) {
                    [audioPCMTracks addObject:pcm];
                }
            }
        }
        BOOL hasAudio = includeAudio && audioPCMTracks.count > 0;

        // Setup video reader
        NSError *readerErr = nil;
        AVAssetReader *videoReader = [AVAssetReader assetReaderWithAsset:asset error:&readerErr];
        if (readerErr || !videoReader) {
            edzet_set_err(errOut, readerErr ? [readerErr localizedDescription] : @"failed to create AVAssetReader");
            return -1;
        }
        NSDictionary *readerVideoSettings = @{
            (NSString *)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange),
        };
        AVAssetReaderTrackOutput *videoOutput = [AVAssetReaderTrackOutput assetReaderTrackOutputWithTrack:videoTrack
                                                                                           outputSettings:readerVideoSettings];
        videoOutput.alwaysCopiesSampleData = NO;
        [videoReader addOutput:videoOutput];
        if (![videoReader startReading]) {
            edzet_set_err(errOut, videoReader.error ? [videoReader.error localizedDescription] : @"failed to start reading raw.mov");
            return -1;
        }

        // Reuse shared Metal CIContext (thread-safe, avoids repeated shader/pipeline warmup)
        CIContext *ciContext = edzet_shared_export_ci_context();

        // Setup AVAssetWriter for MP4
        NSURL *outURL = [NSURL fileURLWithPath:outputPath];
        [[NSFileManager defaultManager] removeItemAtURL:outURL error:nil];
        NSError *writerErr = nil;
        AVAssetWriter *writer = [AVAssetWriter assetWriterWithURL:outURL fileType:AVFileTypeMPEG4 error:&writerErr];
        if (writerErr || !writer) {
            edzet_set_err(errOut, writerErr ? [writerErr localizedDescription] : @"failed to create MP4 writer");
            return -1;
        }
        BOOL isIntermediate = [quality isEqualToString:@"intermediate"];
        // Skip moov-relocation rewrite pass on throwaway FFmpeg intermediates.
        writer.shouldOptimizeForNetworkUse = !isIntermediate;

        BOOL useHEVC = [codecStr isEqualToString:@"hevc"] || isIntermediate;
        AVVideoCodecType videoCodec = useHEVC ? AVVideoCodecTypeHEVC : AVVideoCodecTypeH264;
        double bitRateMultiplier = 1.6; // "balanced"
        if ([quality isEqualToString:@"tiny"]) {
            bitRateMultiplier = 0.9;
        } else if ([quality isEqualToString:@"standard"]) {
            bitRateMultiplier = 2.2;
        } else if ([quality isEqualToString:@"high"]) {
            bitRateMultiplier = 4.5;
        } else if (isIntermediate) {
            bitRateMultiplier = 6.0;
        }
        int64_t avgBitrate = (int64_t)((double)outW * (double)outH * bitRateMultiplier);
        if (useHEVC && !isIntermediate) {
            avgBitrate = (int64_t)((double)avgBitrate * 0.72);
        }
        if (targetVideoKbps > 0) {
            avgBitrate = (int64_t)targetVideoKbps * 1000;
        }
        if (avgBitrate < 120000) {
            avgBitrate = 120000;
        }
        NSMutableDictionary *compressionProps = [NSMutableDictionary dictionaryWithDictionary:@{
            AVVideoExpectedSourceFrameRateKey: @(fps),
        }];
        if (isIntermediate) {
            // Fast low-overhead hardware VideoToolbox HEVC constant-quality settings for
            // throwaway FFmpeg intermediate: Apple Silicon's HEVC Media Engine with
            // PrioritizeEncodingSpeedOverQuality + AllowFrameReordering=NO runs ~1.8-2.5x
            // faster than H.264 ABR while preserving crisp near-lossless text for Stage 2.
            compressionProps[AVVideoQualityKey] = @(0.75);
            compressionProps[AVVideoAllowFrameReorderingKey] = @(NO);
            compressionProps[AVVideoMaxKeyFrameIntervalKey] = @(fps);
            compressionProps[@"PrioritizeEncodingSpeedOverQuality"] = @(YES);
        } else {
            compressionProps[AVVideoAverageBitRateKey] = @(avgBitrate);
            if (!useHEVC) {
                compressionProps[AVVideoProfileLevelKey] = AVVideoProfileLevelH264HighAutoLevel;
            }
        }
        NSDictionary *videoOutSettings = @{
            AVVideoCodecKey: videoCodec,
            AVVideoWidthKey: @(outW),
            AVVideoHeightKey: @(outH),
            AVVideoCompressionPropertiesKey: compressionProps,
        };
        AVAssetWriterInput *videoIn = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeVideo outputSettings:videoOutSettings];
        videoIn.expectsMediaDataInRealTime = NO;
        NSDictionary *pbAttrs = @{
            (NSString *)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA),
            (NSString *)kCVPixelBufferWidthKey: @(outW),
            (NSString *)kCVPixelBufferHeightKey: @(outH),
            (NSString *)kCVPixelBufferIOSurfacePropertiesKey: @{},
            (NSString *)kCVPixelBufferMetalCompatibilityKey: @(YES),
        };
        AVAssetWriterInputPixelBufferAdaptor *adaptor =
            [AVAssetWriterInputPixelBufferAdaptor assetWriterInputPixelBufferAdaptorWithAssetWriterInput:videoIn
                                                                             sourcePixelBufferAttributes:pbAttrs];
        [writer addInput:videoIn];

        AVAssetWriterInput *audioIn = nil;
        if (hasAudio) {
            NSDictionary *audioOutSettings = @{
                AVFormatIDKey: @(kAudioFormatMPEG4AAC),
                AVSampleRateKey: @(48000),
                AVNumberOfChannelsKey: @(2),
                AVEncoderBitRateKey: @(192000),
            };
            audioIn = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeAudio outputSettings:audioOutSettings];
            audioIn.expectsMediaDataInRealTime = NO;
            if ([writer canAddInput:audioIn]) {
                [writer addInput:audioIn];
            } else {
                audioIn = nil;
            }
        }

        if (![writer startWriting]) {
            edzet_set_err(errOut, writer.error ? [writer.error localizedDescription] : @"failed to start MP4 writer");
            return -1;
        }
        [writer startSessionAtSourceTime:kCMTimeZero];

        // Pre-mix audio into a float32 stereo 48kHz buffer so audioIn can be fed concurrently with videoIn
        // (prevents AVAssetWriter multi-track interleaving deadlocks).
        const int audioSampleRate = 48000;
        const int audioChannels = 2;
        int64_t totalOutSamples = 0;
        float *mixBuf = NULL;
        if (audioIn && hasAudio) {
            double desktopVol = audioSpec[@"desktopVolume"] ? [audioSpec[@"desktopVolume"] doubleValue] : 0.8;
            double micVol = audioSpec[@"micVolume"] ? [audioSpec[@"micVolume"] doubleValue] : 1.0;
            double muteAbove = audioSpec[@"muteAboveSpeed"] ? [audioSpec[@"muteAboveSpeed"] doubleValue] : 2.0;
            totalOutSamples = (int64_t)llround(((double)totalOutMs / 1000.0) * (double)audioSampleRate);
            if (totalOutSamples > 0) {
                mixBuf = (float *)calloc((size_t)(totalOutSamples * audioChannels), sizeof(float));
                if (mixBuf) {
                    for (NSDictionary *seg in segments) {
                        double outStartMs = [seg[@"outStartMs"] doubleValue];
                        double outEndMs = [seg[@"outEndMs"] doubleValue];
                        double srcStartMs = [seg[@"srcStartMs"] doubleValue];
                        double speed = [seg[@"speed"] doubleValue];
                        BOOL mute = [seg[@"muteAudio"] boolValue] || (speed > muteAbove);
                        if (mute) continue;
                        if (speed <= 0.0) speed = 1.0;

                        int64_t outS0 = (int64_t)llround((outStartMs / 1000.0) * audioSampleRate);
                        int64_t outS1 = (int64_t)llround((outEndMs / 1000.0) * audioSampleRate);
                        if (outS0 < 0) outS0 = 0;
                        if (outS1 > totalOutSamples) outS1 = totalOutSamples;
                        int64_t segLen = outS1 - outS0;
                        if (segLen <= 0) continue;

                        double fadeInMs = [seg[@"crossfadeInMs"] doubleValue];
                        double fadeOutMs = [seg[@"crossfadeOutMs"] doubleValue];
                        if (outroEnabled && seg == segments.lastObject && fadeOutMs < 35.0) {
                            fadeOutMs = 35.0;
                        }
                        if (fadeInMs < 0) fadeInMs = 0.0;
                        if (fadeOutMs < 0) fadeOutMs = 0.0;
                        int64_t fadeInSamples = (int64_t)llround((fadeInMs / 1000.0) * audioSampleRate);
                        int64_t fadeOutSamples = (int64_t)llround((fadeOutMs / 1000.0) * audioSampleRate);
                        int64_t maxFadeSamples = segLen / 2;
                        if (fadeInSamples > maxFadeSamples) fadeInSamples = maxFadeSamples;
                        if (fadeOutSamples > maxFadeSamples) fadeOutSamples = maxFadeSamples;

                        for (NSUInteger tIdx = 0; tIdx < audioPCMTracks.count; tIdx++) {
                            double vol = (tIdx == 0) ? desktopVol : micVol;
                            if (audioTrackRoles && tIdx < audioTrackRoles.count) {
                                NSString *role = audioTrackRoles[tIdx];
                                if ([role isEqualToString:@"mic"]) {
                                    vol = micVol;
                                } else if ([role isEqualToString:@"desktop"]) {
                                    vol = desktopVol;
                                }
                            }
                            if (vol <= 0.0001) continue;
                            NSData *pcmData = audioPCMTracks[tIdx];
                            const float *srcSamples = (const float *)pcmData.bytes;
                            int64_t srcTotalSamples = (int64_t)(pcmData.length / (sizeof(float) * audioChannels));
                            if (srcTotalSamples <= 0) continue;

                            double srcBase = (srcStartMs / 1000.0) * audioSampleRate;
                            for (int64_t i = 0; i < segLen; i++) {
                                double srcPos = srcBase + (double)i * speed;
                                int64_t s0 = (int64_t)floor(srcPos);
                                if (s0 < 0 || s0 >= srcTotalSamples) continue;
                                int64_t s1 = (s0 + 1 < srcTotalSamples) ? (s0 + 1) : s0;
                                float frac = (float)(srcPos - (double)s0);

                                float gain = (float)vol;
                                if (fadeInSamples > 0 && i < fadeInSamples) {
                                    gain *= (float)i / (float)fadeInSamples;
                                }
                                if (fadeOutSamples > 0 && (segLen - 1 - i) < fadeOutSamples) {
                                    gain *= (float)(segLen - 1 - i) / (float)fadeOutSamples;
                                }

                                int64_t dstIdx = (outS0 + i) * audioChannels;
                                for (int c = 0; c < audioChannels; c++) {
                                    float v0 = srcSamples[s0 * audioChannels + c];
                                    float v1 = srcSamples[s1 * audioChannels + c];
                                    float sample = (v0 + (v1 - v0) * frac) * gain;
                                    mixBuf[dstIdx + c] += sample;
                                }
                            }
                        }
                    }
                    // Soft limiter to prevent hard clipping when summing multiple audio tracks
                    int64_t totalFloats = totalOutSamples * audioChannels;
                    for (int64_t idx = 0; idx < totalFloats; idx++) {
                        float v = mixBuf[idx];
                        if (v > 0.9f || v < -0.9f) {
                            mixBuf[idx] = tanhf(v);
                        }
                    }
                }
            }
        }

        // Feed audioIn concurrently on a background queue while videoIn writes frames
        dispatch_group_t audioGroup = dispatch_group_create();
        if (audioIn && mixBuf && totalOutSamples > 0) {
            dispatch_group_async(audioGroup, dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
                AudioStreamBasicDescription asbd;
                memset(&asbd, 0, sizeof(asbd));
                asbd.mSampleRate = audioSampleRate;
                asbd.mFormatID = kAudioFormatLinearPCM;
                asbd.mFormatFlags = kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked;
                asbd.mFramesPerPacket = 1;
                asbd.mChannelsPerFrame = audioChannels;
                asbd.mBitsPerChannel = 32;
                asbd.mBytesPerFrame = audioChannels * sizeof(float);
                asbd.mBytesPerPacket = asbd.mBytesPerFrame;

                CMAudioFormatDescriptionRef fmtDesc = NULL;
                CMAudioFormatDescriptionCreate(kCFAllocatorDefault, &asbd, 0, NULL, 0, NULL, NULL, &fmtDesc);

                const int64_t chunkFrames = 1024;
                for (int64_t offset = 0; offset < totalOutSamples && fmtDesc; offset += chunkFrames) {
                    if (edzetRecorderExportIsCancelled(exportID) || writer.status != AVAssetWriterStatusWriting) {
                        break;
                    }
                    int64_t n = MIN(chunkFrames, totalOutSamples - offset);
                    size_t byteLen = (size_t)(n * audioChannels * sizeof(float));
                    CMBlockBufferRef bb = NULL;
                    OSStatus st = CMBlockBufferCreateWithMemoryBlock(kCFAllocatorDefault, NULL, byteLen,
                                                                     kCFAllocatorDefault, NULL, 0, byteLen, 0, &bb);
                    if (st != kCMBlockBufferNoErr || !bb) break;
                    CMBlockBufferReplaceDataBytes(mixBuf + offset * audioChannels, bb, 0, byteLen);

                    CMSampleTimingInfo timing;
                    timing.duration = CMTimeMake(1, audioSampleRate);
                    timing.presentationTimeStamp = CMTimeMake(offset, audioSampleRate);
                    timing.decodeTimeStamp = kCMTimeInvalid;

                    CMSampleBufferRef sb = NULL;
                    st = CMSampleBufferCreate(kCFAllocatorDefault, bb, true, NULL, NULL, fmtDesc,
                                              (CMItemCount)n, 1, &timing, 0, NULL, &sb);
                    CFRelease(bb);
                    if (st != noErr || !sb) break;

                    while (!audioIn.readyForMoreMediaData && writer.status == AVAssetWriterStatusWriting && !edzetRecorderExportIsCancelled(exportID)) {
                        usleep(250);
                    }
                    if (writer.status == AVAssetWriterStatusWriting && !edzetRecorderExportIsCancelled(exportID)) {
                        [audioIn appendSampleBuffer:sb];
                    }
                    CFRelease(sb);
                }
                if (fmtDesc) CFRelease(fmtDesc);
                [audioIn markAsFinished];
            });
        } else if (audioIn) {
            [audioIn markAsFinished];
        }

        CGColorSpaceRef srgbCS = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);

        double paddingPct = [canvas[@"paddingPct"] doubleValue];
        if (paddingPct < 0.0) paddingPct = 0.0;
        if (paddingPct > 0.35) paddingPct = 0.35;
        double cornerRadius = [canvas[@"cornerRadiusPx"] doubleValue];
        if (cornerRadius < 0.0) cornerRadius = 0.0;
        NSString *shadowStyle = canvas[@"shadow"] ?: @"none";
        NSString *aspectRatio = canvas[@"aspectRatio"] ?: @"16:9";
        NSString *verticalFraming = canvas[@"verticalFraming"] ?: @"auto-follow";
        BOOL isFrameless = (paddingPct <= 0.0001 && cornerRadius <= 0.5 && [shadowStyle isEqualToString:@"none"]);
        BOOL isSourceAspect = [aspectRatio isEqualToString:@"source"];
        BOOL useAutoFollow = [aspectRatio isEqualToString:@"9:16"] && [verticalFraming isEqualToString:@"auto-follow"];
        double splitRatio = [canvas[@"splitRatio"] doubleValue];
        if (splitRatio < 0.30 || splitRatio > 0.75) {
            splitRatio = 0.58;
        }

        // Pre-build & GPU-materialize static background once per export job.
        // Skip expensive gradient backdrop materialization for frameless source-aspect exports without an outro.
        NSDictionary *bgSpec = canvas[@"background"];
        CIImage *bgImage = nil;
        CVPixelBufferRef bgMaterializedPB = NULL;
        if (isFrameless && isSourceAspect && !outroEnabled) {
            bgImage = [CIImage imageWithColor:[CIColor colorWithRed:0 green:0 blue:0 alpha:1]];
            bgImage = [bgImage imageByCroppingToRect:CGRectMake(0, 0, (double)outW, (double)outH)];
        } else {
            bgImage = edzet_build_background_image(bgSpec, outW, outH);
            NSString *bgKind = [bgSpec[@"kind"] isKindOfClass:[NSString class]] ? bgSpec[@"kind"] : @"solid";
            if (![bgKind isEqualToString:@"solid"]) {
                bgMaterializedPB = edzet_create_metal_pixel_buffer(outW, outH);
                if (bgMaterializedPB) {
                    [ciContext render:bgImage
                      toCVPixelBuffer:bgMaterializedPB
                               bounds:CGRectMake(0, 0, (double)outW, (double)outH)
                           colorSpace:srgbCS];
                    bgImage = [CIImage imageWithCVPixelBuffer:bgMaterializedPB];
                }
            }
        }
        EdzetCardDecorationCache *decoCache = [[EdzetCardDecorationCache alloc] initWithCIContext:ciContext
                                                                                       colorSpace:srgbCS
                                                                                       maxEntries:16];

        int64_t contentFrames = (int64_t)llround(((double)contentOutMs / 1000.0) * (double)fps);
        if (contentFrames < 1) contentFrames = 1;
        int64_t outroFrames = outroEnabled ? (int64_t)llround(((double)outroDurationMs / 1000.0) * (double)fps) : 0;
        int64_t totalFrames = contentFrames + outroFrames;

        // Maintain current & next decoded source frame from videoReader (rebased to first frame PTS)
        CMSampleBufferRef curSB = [videoOutput copyNextSampleBuffer];
        CMSampleBufferRef nextSB = curSB ? [videoOutput copyNextSampleBuffer] : NULL;
        double firstVideoSrcMs = curSB ? CMTimeGetSeconds(CMSampleBufferGetPresentationTimeStamp(curSB)) * 1000.0 : 0.0;
        double curSrcMs = 0.0;
        double nextSrcMs = nextSB ? (CMTimeGetSeconds(CMSampleBufferGetPresentationTimeStamp(nextSB)) * 1000.0 - firstVideoSrcMs) : 1e12;

        int64_t writtenFrames = 0;
        BOOL cancelled = NO;
        CIImage *lastContentComposite = nil;

        CIRenderTask *pendingTask = nil;
        CVPixelBufferRef pendingPB = NULL;
        CMSampleBufferRef pendingSrcSB = NULL;
        CMTime pendingPTS = kCMTimeInvalid;

        NSUInteger segIdx = 0;
        for (int64_t frameIdx = 0; frameIdx < totalFrames; frameIdx++) {
            @autoreleasepool {
                if (edzetRecorderExportIsCancelled(exportID)) {
                    cancelled = YES;
                    break;
                }

                CIImage *composite = bgImage;

                if (outroEnabled && frameIdx >= contentFrames) {
                    int64_t outroIdx = frameIdx - contentFrames;
                    double outroElapsedMs = ((double)outroIdx * 1000.0) / (double)fps;
                    double outroT = (outroDurationMs > 0) ? edzet_clamp01(outroElapsedMs / (double)outroDurationMs) : 1.0;
                    CIImage *outroCard = edzet_render_outro_frame(outroSpec, canvas[@"background"], bgImage, outW, outH, outroT);
                    if (outroElapsedMs < 280.0 && lastContentComposite) {
                        double blendAlpha = edzet_ease_out_cubic(outroElapsedMs / 280.0);
                        CIFilter *dissolve = [CIFilter filterWithName:@"CIDissolveTransition"];
                        [dissolve setValue:lastContentComposite forKey:kCIInputImageKey];
                        [dissolve setValue:outroCard forKey:kCIInputTargetImageKey];
                        [dissolve setValue:@(blendAlpha) forKey:kCIInputTimeKey];
                        CIImage *blended = dissolve.outputImage;
                        composite = blended ? [blended imageByCroppingToRect:CGRectMake(0, 0, outW, outH)] : outroCard;
                    } else {
                        composite = outroCard;
                    }
                } else {
                    double outMs = ((double)frameIdx * 1000.0) / (double)fps;
                    while (segIdx + 1 < segments.count && outMs >= [segments[segIdx][@"outEndMs"] doubleValue]) {
                        segIdx++;
                    }
                    NSDictionary *seg = segments[segIdx];
                    double segOutStart = [seg[@"outStartMs"] doubleValue];
                    double segSrcStart = [seg[@"srcStartMs"] doubleValue];
                    double segSpeed = [seg[@"speed"] doubleValue];
                    if (segSpeed <= 0.0) segSpeed = 1.0;
                    double targetSrcMs = segSrcStart + (outMs - segOutStart) * segSpeed;

                    // Advance source reader to closest frame <= targetSrcMs
                    while (nextSB && nextSrcMs <= targetSrcMs) {
                        if (curSB) CFRelease(curSB);
                        curSB = nextSB;
                        curSrcMs = nextSrcMs;
                        nextSB = [videoOutput copyNextSampleBuffer];
                        nextSrcMs = nextSB ? (CMTimeGetSeconds(CMSampleBufferGetPresentationTimeStamp(nextSB)) * 1000.0 - firstVideoSrcMs) : 1e12;
                    }

                    CVImageBufferRef srcPB = curSB ? CMSampleBufferGetImageBuffer(curSB) : NULL;

                    if (srcPB) {
                        CIImage *srcImg = [CIImage imageWithCVPixelBuffer:srcPB];
                        CGRect srcExt = srcImg.extent;
                        if (srcExt.size.width > 0 && srcExt.size.height > 0) {
                            double padX = outW * paddingPct;
                            double padY = outH * paddingPct;
                            double availW = MAX(16.0, outW - 2.0 * padX);
                            double availH = MAX(16.0, outH - 2.0 * padY);

                            double zoom = 1.0, cx = 0.5, cy = 0.5;
                            BOOL hasCropRect = NO, hasSplit = NO;
                            double cropRect[4] = {0, 0, 1, 1};
                            double splitTop[4] = {0, 0, 1, 1};
                            double splitBot[4] = {0, 0, 1, 1};
                            if (camera.count > 0) {
                                edzet_eval_camera_state(camera, targetSrcMs, &zoom, &cx, &cy, &hasCropRect, cropRect, &hasSplit, splitTop, splitBot);
                            }

                            if (hasSplit) {
                                // Vertical 2-Pane Split-Stack: composite top & bottom rounded cards over backdrop.
                                double gap = MAX(12.0, round((double)outH * 0.018));
                                double topH = round((availH - gap) * splitRatio);
                                double botH = MAX(16.0, availH - gap - topH);
                                CGRect botSlot = CGRectMake(padX, padY, availW, botH);
                                CGRect topSlot = CGRectMake(padX, padY + botH + gap, availW, topH);
                                composite = edzet_composite_rounded_card(
                                    srcImg, srcExt, splitTop, topSlot,
                                    NO, NO, cornerRadius, shadowStyle, outW, outH, composite, bgImage, decoCache);
                                composite = edzet_composite_rounded_card(
                                    srcImg, srcExt, splitBot, botSlot,
                                    YES, YES, cornerRadius, shadowStyle, outW, outH, composite, bgImage, decoCache);
                            } else if (hasCropRect) {
                                // Smart Pane Director or per-segment CustomCropRect inside padded rounded card.
                                CGRect slot = CGRectMake(padX, padY, availW, availH);
                                composite = edzet_composite_rounded_card(
                                    srcImg, srcExt, cropRect, slot,
                                    NO, NO, cornerRadius, shadowStyle, outW, outH, composite, bgImage, decoCache);
                            } else {
                                // Camera target-aspect crop/zoom when 9:16 auto-follow is active, or full frame.
                                CIImage *cropped = srcImg;
                                double cropX = srcExt.origin.x;
                                double cropY = srcExt.origin.y;
                                double cropW = srcExt.size.width;
                                double cropH = srcExt.size.height;
                                if (useAutoFollow) {
                                    double srcW = srcExt.size.width;
                                    double srcH = srcExt.size.height;
                                    double targetAR = availW / availH;
                                    double baseW, baseH;
                                    if (srcW / srcH > targetAR) {
                                        baseH = srcH;
                                        baseW = srcH * targetAR;
                                    } else {
                                        baseW = srcW;
                                        baseH = srcW / targetAR;
                                    }
                                    cropW = MIN(srcW, baseW / zoom);
                                    cropH = MIN(srcH, baseH / zoom);
                                    double ciCY = 1.0 - cy; // UI top-left -> CI bottom-left
                                    cropX = srcExt.origin.x + cx * srcW - cropW * 0.5;
                                    cropY = srcExt.origin.y + ciCY * srcH - cropH * 0.5;
                                    if (cropX < srcExt.origin.x) cropX = srcExt.origin.x;
                                    if (cropY < srcExt.origin.y) cropY = srcExt.origin.y;
                                    if (cropX + cropW > CGRectGetMaxX(srcExt)) cropX = CGRectGetMaxX(srcExt) - cropW;
                                    if (cropY + cropH > CGRectGetMaxY(srcExt)) cropY = CGRectGetMaxY(srcExt) - cropH;
                                    cropped = [srcImg imageByCroppingToRect:CGRectMake(cropX, cropY, cropW, cropH)];
                                }

                                // Scale & position into padded inner rect in a single affine transform.
                                // When frameless (padding=0, cornerRadius=0, shadow="none") with source aspect
                                // (or matching frame aspect within 2px), composite edge-to-edge filling 100%
                                // of the output frame with zero margin, zero corner clipping, and zero shadow.
                                double scale = MIN(availW / cropW, availH / cropH);
                                double drawW = round(cropW * scale);
                                double drawH = round(cropH * scale);
                                if (isFrameless && (isSourceAspect || (fabs(drawW - (double)outW) <= 2.0 && fabs(drawH - (double)outH) <= 2.0))) {
                                    double sx = (double)outW / cropW;
                                    double sy = (double)outH / cropH;
                                    CGAffineTransform xform = CGAffineTransformMake(sx, 0.0, 0.0, sy, -cropX * sx, -cropY * sy);
                                    composite = [[cropped imageByApplyingTransform:xform]
                                        imageByCroppingToRect:CGRectMake(0, 0, (double)outW, (double)outH)];
                                } else {
                                    double drawX = round((outW - drawW) * 0.5);
                                    double drawY = round((outH - drawH) * 0.5);

                                    double sx = drawW / cropW;
                                    double sy = drawH / cropH;
                                    CGAffineTransform xform = CGAffineTransformMake(sx, 0.0, 0.0, sy, drawX - cropX * sx, drawY - cropY * sy);
                                    CIImage *scaled = [cropped imageByApplyingTransform:xform];

                                    composite = edzet_apply_card_decoration(
                                        scaled, drawX, drawY, drawW, drawH,
                                        cornerRadius, shadowStyle, outW, outH,
                                        composite, bgImage, decoCache);
                                }
                            }
                        }
                    }

                    // Snapshot final content frame into an independent CGImage for clean cross-dissolve into outro
                    // (since curSB's CVPixelBuffer is released/recycled after the content loop).
                    if (outroEnabled && frameIdx == contentFrames - 1) {
                        CGImageRef snapCG = [ciContext createCGImage:composite fromRect:CGRectMake(0, 0, outW, outH)];
                        if (snapCG) {
                            lastContentComposite = [CIImage imageWithCGImage:snapCG];
                            CGImageRelease(snapCG);
                        }
                    }
                }

                // Kick off asynchronous Metal render into a pooled pixel buffer so GPU compositing
                // for frame N runs in parallel with VideoToolbox encoding frame N-1.
                CVPixelBufferRef outPB = NULL;
                CVReturn cvRet = CVPixelBufferPoolCreatePixelBuffer(kCFAllocatorDefault, adaptor.pixelBufferPool, &outPB);
                if (cvRet != kCVReturnSuccess || !outPB) {
                    edzet_set_err(errOut, @"failed to allocate output CVPixelBuffer");
                    cancelled = YES;
                    break;
                }

                CIRenderDestination *dest = [[CIRenderDestination alloc] initWithPixelBuffer:outPB];
                dest.colorSpace = srgbCS;
                NSError *renErr = nil;
                CIRenderTask *curTask = [ciContext startTaskToRender:composite
                                                            fromRect:CGRectMake(0, 0, outW, outH)
                                                       toDestination:dest
                                                             atPoint:CGPointZero
                                                               error:&renErr];
                if (!curTask) {
                    // Fallback to synchronous render if async task creation fails
                    [ciContext render:composite
                      toCVPixelBuffer:outPB
                               bounds:CGRectMake(0, 0, outW, outH)
                           colorSpace:srgbCS];
                }

                // Retain current source sample buffer while curTask may read from it on GPU.
                CMSampleBufferRef curRetainedSrc = (curTask && curSB) ? (CMSampleBufferRef)CFRetain(curSB) : NULL;

                // Flush previous in-flight frame to VideoToolbox while GPU renders current frame.
                if (pendingPB) {
                    if (pendingTask) {
                        [pendingTask waitUntilCompletedAndReturnError:nil];
                        pendingTask = nil;
                    }
                    if (pendingSrcSB) {
                        CFRelease(pendingSrcSB);
                        pendingSrcSB = NULL;
                    }

                    while (!videoIn.readyForMoreMediaData && writer.status == AVAssetWriterStatusWriting) {
                        if (edzetRecorderExportIsCancelled(exportID)) {
                            cancelled = YES;
                            break;
                        }
                        usleep(200);
                    }
                    if (cancelled || writer.status != AVAssetWriterStatusWriting) {
                        CVPixelBufferRelease(pendingPB);
                        pendingPB = NULL;
                        if (curTask) [curTask waitUntilCompletedAndReturnError:nil];
                        if (curRetainedSrc) CFRelease(curRetainedSrc);
                        CVPixelBufferRelease(outPB);
                        cancelled = YES;
                        break;
                    }

                    BOOL ok = [adaptor appendPixelBuffer:pendingPB withPresentationTime:pendingPTS];
                    CVPixelBufferRelease(pendingPB);
                    pendingPB = NULL;
                    if (!ok) {
                        if (curTask) [curTask waitUntilCompletedAndReturnError:nil];
                        if (curRetainedSrc) CFRelease(curRetainedSrc);
                        CVPixelBufferRelease(outPB);
                        edzet_set_err(errOut, writer.error ? [writer.error localizedDescription] : @"failed to append video frame");
                        cancelled = YES;
                        break;
                    }
                    writtenFrames++;
                }

                pendingTask = curTask;
                pendingPB = outPB;
                pendingSrcSB = curRetainedSrc;
                pendingPTS = CMTimeMake(frameIdx, fps);

                if (frameIdx % 5 == 0 || frameIdx == totalFrames - 1) {
                    double prog = (double)(frameIdx + 1) / (double)totalFrames;
                    if (hasAudio) prog *= 0.90;
                    edzetRecorderExportProgress(exportID, prog);
                }
            }
        }

        // Flush final in-flight rendered frame.
        if (pendingPB) {
            if (pendingTask) {
                [pendingTask waitUntilCompletedAndReturnError:nil];
                pendingTask = nil;
            }
            if (pendingSrcSB) {
                CFRelease(pendingSrcSB);
                pendingSrcSB = NULL;
            }
            if (!cancelled) {
                while (!videoIn.readyForMoreMediaData && writer.status == AVAssetWriterStatusWriting) {
                    if (edzetRecorderExportIsCancelled(exportID)) {
                        cancelled = YES;
                        break;
                    }
                    usleep(200);
                }
                if (!cancelled && writer.status == AVAssetWriterStatusWriting) {
                    BOOL ok = [adaptor appendPixelBuffer:pendingPB withPresentationTime:pendingPTS];
                    if (!ok) {
                        edzet_set_err(errOut, writer.error ? [writer.error localizedDescription] : @"failed to append video frame");
                        cancelled = YES;
                    } else {
                        writtenFrames++;
                    }
                }
            }
            CVPixelBufferRelease(pendingPB);
            pendingPB = NULL;
        }

        if (curSB) CFRelease(curSB);
        if (nextSB) CFRelease(nextSB);
        decoCache = nil;
        bgImage = nil;
        if (bgMaterializedPB) {
            CVPixelBufferRelease(bgMaterializedPB);
            bgMaterializedPB = NULL;
        }
        [ciContext clearCaches];
        CGColorSpaceRelease(srgbCS);
        [videoReader cancelReading];

        if (cancelled) {
            [writer cancelWriting];
            dispatch_group_wait(audioGroup, DISPATCH_TIME_FOREVER);
            if (mixBuf) free(mixBuf);
            [[NSFileManager defaultManager] removeItemAtURL:outURL error:nil];
            if (errOut && !*errOut) {
                edzet_set_err(errOut, @"export cancelled");
            }
            return -1;
        }

        [videoIn markAsFinished];
        dispatch_group_wait(audioGroup, DISPATCH_TIME_FOREVER);
        if (mixBuf) free(mixBuf);
        if (audioIn && hasAudio) {
            edzetRecorderExportProgress(exportID, 0.98);
        }

        dispatch_semaphore_t finSem = dispatch_semaphore_create(0);
        [writer finishWritingWithCompletionHandler:^{
            dispatch_semaphore_signal(finSem);
        }];
        if (dispatch_semaphore_wait(finSem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(120 * NSEC_PER_SEC))) != 0) {
            edzet_set_err(errOut, @"timed out finalizing MP4");
            return -1;
        }

        if (writer.status != AVAssetWriterStatusCompleted) {
            edzet_set_err(errOut, writer.error ? [writer.error localizedDescription] : @"failed to finalize MP4");
            return -1;
        }

        edzetRecorderExportProgress(exportID, 1.0);

        NSDictionary *attrs = [[NSFileManager defaultManager] attributesOfItemAtPath:outputPath error:nil];
        out->durationMs = totalOutMs;
        out->bytes = [attrs[NSFileSize] longLongValue];
        out->width = outW;
        out->height = outH;
        out->frameCount = writtenFrames;
        return 0;
    }
}

#pragma mark - Headless Test Helpers (No GUI, No TCC)

int edzet_recorder_test_create_synthetic_mov(
    const char *path,
    int width,
    int height,
    int fps,
    int frameCount,
    int withAudio,
    char **errOut
) {
    @autoreleasepool {
        NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
        [[NSFileManager defaultManager] removeItemAtURL:url error:nil];
        NSError *err = nil;
        AVAssetWriter *writer = [AVAssetWriter assetWriterWithURL:url fileType:AVFileTypeQuickTimeMovie error:&err];
        if (err || !writer) {
            edzet_set_err(errOut, err ? [err localizedDescription] : @"writer init failed");
            return -1;
        }

        NSDictionary *vSettings = @{
            AVVideoCodecKey: AVVideoCodecTypeH264,
            AVVideoWidthKey: @(width),
            AVVideoHeightKey: @(height),
        };
        AVAssetWriterInput *vIn = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeVideo outputSettings:vSettings];
        vIn.expectsMediaDataInRealTime = NO;
        NSDictionary *pbAttrs = @{
            (NSString *)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA),
            (NSString *)kCVPixelBufferWidthKey: @(width),
            (NSString *)kCVPixelBufferHeightKey: @(height),
        };
        AVAssetWriterInputPixelBufferAdaptor *adaptor =
            [AVAssetWriterInputPixelBufferAdaptor assetWriterInputPixelBufferAdaptorWithAssetWriterInput:vIn
                                                                             sourcePixelBufferAttributes:pbAttrs];
        [writer addInput:vIn];

        AVAssetWriterInput *aIn1 = nil;
        AVAssetWriterInput *aIn2 = nil;
        if (withAudio) {
            NSDictionary *aSettings = @{
                AVFormatIDKey: @(kAudioFormatMPEG4AAC),
                AVSampleRateKey: @(48000),
                AVNumberOfChannelsKey: @(2),
                AVEncoderBitRateKey: @(128000),
            };
            aIn1 = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeAudio outputSettings:aSettings];
            aIn2 = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeAudio outputSettings:aSettings];
            [writer addInput:aIn1];
            [writer addInput:aIn2];
        }

        if (![writer startWriting]) {
            edzet_set_err(errOut, writer.error ? [writer.error localizedDescription] : @"startWriting failed");
            return -1;
        }
        [writer startSessionAtSourceTime:kCMTimeZero];

        // Write video and audio tracks concurrently to prevent AVAssetWriter interleaving stalls.
        dispatch_group_t grp = dispatch_group_create();
        dispatch_queue_t q = dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0);

        dispatch_group_async(grp, q, ^{
            // Distinct colored quadrants:
            // Top-Left: Red, Top-Right: Blue, Bottom-Left: Green, Bottom-Right: Yellow
            for (int f = 0; f < frameCount && writer.status == AVAssetWriterStatusWriting; f++) {
                while (!vIn.readyForMoreMediaData && writer.status == AVAssetWriterStatusWriting) usleep(1000);
                if (writer.status != AVAssetWriterStatusWriting) break;
                CVPixelBufferRef pb = NULL;
                CVPixelBufferPoolCreatePixelBuffer(kCFAllocatorDefault, adaptor.pixelBufferPool, &pb);
                if (!pb) continue;
                CVPixelBufferLockBaseAddress(pb, 0);
                uint8_t *base = (uint8_t *)CVPixelBufferGetBaseAddress(pb);
                size_t bpr = CVPixelBufferGetBytesPerRow(pb);
                for (int y = 0; y < height; y++) {
                    uint8_t *row = base + y * bpr;
                    for (int x = 0; x < width; x++) {
                        uint8_t r = 0, g = 0, b = 0;
                        if (y < height / 2 && x < width / 2) {
                            r = 240; g = 20; b = 20; // Top-left Red
                        } else if (y < height / 2 && x >= width / 2) {
                            r = 20; g = 20; b = 240; // Top-right Blue
                        } else if (y >= height / 2 && x < width / 2) {
                            r = 20; g = 220; b = 20; // Bottom-left Green
                        } else {
                            r = 240; g = 220; b = 20; // Bottom-right Yellow
                        }
                        row[x * 4 + 0] = b;
                        row[x * 4 + 1] = g;
                        row[x * 4 + 2] = r;
                        row[x * 4 + 3] = 255;
                    }
                }
                CVPixelBufferUnlockBaseAddress(pb, 0);
                [adaptor appendPixelBuffer:pb withPresentationTime:CMTimeMake(f, fps)];
                CVPixelBufferRelease(pb);
            }
            [vIn markAsFinished];
        });

        if (withAudio && aIn1 && aIn2) {
            const int sr = 48000;
            const int ch = 2;
            int64_t totalSamples = (int64_t)llround(((double)frameCount / (double)fps) * sr);
            void (^launchSine)(AVAssetWriterInput *, double) = ^(AVAssetWriterInput *input, double freq) {
                dispatch_group_async(grp, q, ^{
                    AudioStreamBasicDescription asbd;
                    memset(&asbd, 0, sizeof(asbd));
                    asbd.mSampleRate = sr;
                    asbd.mFormatID = kAudioFormatLinearPCM;
                    asbd.mFormatFlags = kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked;
                    asbd.mFramesPerPacket = 1;
                    asbd.mChannelsPerFrame = ch;
                    asbd.mBitsPerChannel = 32;
                    asbd.mBytesPerFrame = ch * sizeof(float);
                    asbd.mBytesPerPacket = asbd.mBytesPerFrame;

                    CMAudioFormatDescriptionRef fmt = NULL;
                    CMAudioFormatDescriptionCreate(kCFAllocatorDefault, &asbd, 0, NULL, 0, NULL, NULL, &fmt);

                    const int64_t chunk = 1024;
                    float buf[1024 * 2];
                    for (int64_t off = 0; off < totalSamples && fmt && writer.status == AVAssetWriterStatusWriting; off += chunk) {
                        int64_t n = MIN(chunk, totalSamples - off);
                        for (int64_t i = 0; i < n; i++) {
                            float val = 0.25f * sinf((float)(2.0 * M_PI * freq * (double)(off + i) / (double)sr));
                            buf[i * 2 + 0] = val;
                            buf[i * 2 + 1] = val;
                        }
                        size_t bytes = (size_t)(n * ch * sizeof(float));
                        CMBlockBufferRef bb = NULL;
                        CMBlockBufferCreateWithMemoryBlock(kCFAllocatorDefault, NULL, bytes, kCFAllocatorDefault, NULL, 0, bytes, 0, &bb);
                        CMBlockBufferReplaceDataBytes(buf, bb, 0, bytes);
                        CMSampleTimingInfo timing = { CMTimeMake(1, sr), CMTimeMake(off, sr), kCMTimeInvalid };
                        CMSampleBufferRef sb = NULL;
                        CMSampleBufferCreate(kCFAllocatorDefault, bb, true, NULL, NULL, fmt, (CMItemCount)n, 1, &timing, 0, NULL, &sb);
                        CFRelease(bb);
                        while (!input.readyForMoreMediaData && writer.status == AVAssetWriterStatusWriting) usleep(1000);
                        if (writer.status == AVAssetWriterStatusWriting) {
                            [input appendSampleBuffer:sb];
                        }
                        CFRelease(sb);
                    }
                    if (fmt) CFRelease(fmt);
                    [input markAsFinished];
                });
            };
            launchSine(aIn1, 440.0);
            launchSine(aIn2, 880.0);
        }

        dispatch_group_wait(grp, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(15 * NSEC_PER_SEC)));

        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        [writer finishWritingWithCompletionHandler:^{
            dispatch_semaphore_signal(sem);
        }];
        dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(10 * NSEC_PER_SEC)));
        if (writer.status != AVAssetWriterStatusCompleted) {
            edzet_set_err(errOut, writer.error ? [writer.error localizedDescription] : @"finishWriting failed");
            return -1;
        }
        return 0;
    }
}

int edzet_recorder_test_inspect_mp4(
    const char *path,
    double sampleTimeSec,
    int *outWidth,
    int *outHeight,
    double *outDurationSec,
    int *outVideoFrames,
    int *outHasAudio,
    uint8_t *outCenterRGBA,
    uint8_t *outCornerRGBA,
    char **errOut
) {
    @autoreleasepool {
        NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
        AVURLAsset *asset = [AVURLAsset URLAssetWithURL:url options:@{AVURLAssetPreferPreciseDurationAndTimingKey: @(YES)}];
        NSArray<AVAssetTrack *> *vTracks = [asset tracksWithMediaType:AVMediaTypeVideo];
        if (vTracks.count == 0) {
            edzet_set_err(errOut, @"no video track in MP4");
            return -1;
        }
        AVAssetTrack *vt = vTracks.firstObject;
        CGSize natSize = vt.naturalSize;
        if (outWidth) *outWidth = (int)llround(natSize.width);
        if (outHeight) *outHeight = (int)llround(natSize.height);
        if (outDurationSec) *outDurationSec = CMTimeGetSeconds(asset.duration);
        if (outHasAudio) *outHasAudio = ([asset tracksWithMediaType:AVMediaTypeAudio].count > 0) ? 1 : 0;

        NSError *err = nil;
        AVAssetReader *reader = [AVAssetReader assetReaderWithAsset:asset error:&err];
        if (err || !reader) {
            edzet_set_err(errOut, err ? [err localizedDescription] : @"reader failed");
            return -1;
        }
        AVAssetReaderTrackOutput *vOut = [AVAssetReaderTrackOutput assetReaderTrackOutputWithTrack:vt outputSettings:@{
            (NSString *)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA),
        }];
        [reader addOutput:vOut];
        [reader startReading];

        int count = 0;
        BOOL sampled = NO;
        while (reader.status == AVAssetReaderStatusReading) {
            CMSampleBufferRef sb = [vOut copyNextSampleBuffer];
            if (!sb) break;
            count++;
            double pts = CMTimeGetSeconds(CMSampleBufferGetPresentationTimeStamp(sb));
            if (!sampled && pts >= sampleTimeSec) {
                CVImageBufferRef pb = CMSampleBufferGetImageBuffer(sb);
                if (pb) {
                    CVPixelBufferLockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
                    uint8_t *base = (uint8_t *)CVPixelBufferGetBaseAddress(pb);
                    size_t bpr = CVPixelBufferGetBytesPerRow(pb);
                    size_t w = CVPixelBufferGetWidth(pb);
                    size_t h = CVPixelBufferGetHeight(pb);
                    if (outCenterRGBA && w > 2 && h > 2) {
                        uint8_t *p = base + (h / 2) * bpr + (w / 2) * 4;
                        outCenterRGBA[0] = p[2]; // R
                        outCenterRGBA[1] = p[1]; // G
                        outCenterRGBA[2] = p[0]; // B
                        outCenterRGBA[3] = p[3]; // A
                    }
                    if (outCornerRGBA && w > 8 && h > 8) {
                        uint8_t *p = base + 4 * bpr + 4 * 4;
                        outCornerRGBA[0] = p[2]; // R
                        outCornerRGBA[1] = p[1]; // G
                        outCornerRGBA[2] = p[0]; // B
                        outCornerRGBA[3] = p[3]; // A
                    }
                    CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
                    sampled = YES;
                }
            }
            CFRelease(sb);
        }
        if (outVideoFrames) *outVideoFrames = count;
        return 0;
    }
}

uint32_t edzet_recorder_test_first_shareable_window_id(void) {
    @autoreleasepool {
        if (!CGPreflightScreenCaptureAccess()) {
            return 0;
        }
        edzet_ensure_cg_initialized();
        __block uint32_t found = 0;
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        [SCShareableContent getShareableContentExcludingDesktopWindows:YES
                                                   onScreenWindowsOnly:YES
                                                     completionHandler:^(SCShareableContent *content, NSError *error) {
            if (content && !error) {
                for (SCWindow *w in content.windows) {
                    if (w.isOnScreen && w.windowLayer == 0 && w.frame.size.width >= 100 && w.frame.size.height >= 100) {
                        found = (uint32_t)w.windowID;
                        break;
                    }
                }
            }
            dispatch_semaphore_signal(sem);
        }];
        dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(3 * NSEC_PER_SEC)));
        return found;
    }
}
