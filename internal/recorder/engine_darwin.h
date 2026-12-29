#ifndef EDZET_RECORDER_ENGINE_DARWIN_H
#define EDZET_RECORDER_ENGINE_DARWIN_H

#include <stdint.h>
#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
    int supported;
    char osVersion[64];
    char reason[256];
    int supportsDesktopAudio;
    int supportsMicrophone;
    int isAdHocSigned;
} EdzetRecorderCapabilities;

typedef struct {
    int granted;
    char screenRecording[32];
    char microphone[32];
    int isAdHocSigned;
    char hint[512];
} EdzetRecorderPermissions;

typedef struct {
    uint64_t sessionID;
    const char *outputMovPath;
    const char *framesIdxPath;
    int fps;
    const char *codec;
    int desktopAudio;
    const char *desktopAudioScope;
    int microphone;
    uintptr_t windowHandle;
    uint32_t targetWindowID;
    int32_t targetPID;
    double targetScaleFactor;
} EdzetCaptureConfig;

typedef struct {
    int64_t durationMediaMs;
    int32_t width;
    int32_t height;
    double scaleFactor;
    int64_t t0HostNs;
    int64_t frameCount;
    int64_t rawBytes;
    char *pauseSpansJSON;
    char *warning;
} EdzetCaptureStopResult;

typedef struct {
    int64_t durationMs;
    int64_t bytes;
    int32_t width;
    int32_t height;
    int64_t frameCount;
} EdzetExportResult;

void edzet_recorder_get_capabilities(EdzetRecorderCapabilities *out);
void edzet_recorder_check_permissions(EdzetRecorderPermissions *out);
int edzet_recorder_open_screen_recording_settings(void);

void *edzet_recorder_start_capture(const EdzetCaptureConfig *cfg, char **errOut);
int edzet_recorder_pause_capture(void *handle, char **errOut);
int edzet_recorder_resume_capture(void *handle, char **errOut);
int edzet_recorder_stop_capture(void *handle, EdzetCaptureStopResult *out, char **errOut);
int edzet_recorder_cancel_capture(void *handle, char **errOut);
void edzet_recorder_free_capture(void *handle);
void edzet_recorder_free_string(char *s);

int edzet_recorder_export_take(uint64_t exportID, const char *specJSON, EdzetExportResult *out, char **errOut);

// Headless test helpers (no GUI, no TCC).
int edzet_recorder_test_create_synthetic_mov(
    const char *path,
    int width,
    int height,
    int fps,
    int frameCount,
    int withAudio,
    char **errOut
);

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
);

uint32_t edzet_recorder_test_first_shareable_window_id(void);

#ifdef __cplusplus
}
#endif

#endif // EDZET_RECORDER_ENGINE_DARWIN_H
