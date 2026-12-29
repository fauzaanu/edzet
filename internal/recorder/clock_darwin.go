//go:build darwin && cgo

package recorder

/*
#cgo LDFLAGS: -framework CoreMedia
#include <CoreMedia/CoreMedia.h>
#include <stdint.h>

static int64_t edzet_recorder_host_clock_now_ns(void) {
    CMClockRef clock = CMClockGetHostTimeClock();
    CMTime now = CMClockGetTime(clock);
    if (!CMTIME_IS_VALID(now) || now.timescale <= 0) {
        return 0;
    }
    CMTime nsTime = CMTimeConvertScale(now, 1000000000, kCMTimeRoundingMethod_Default);
    return (int64_t)nsTime.value;
}
*/
import "C"

func init() {
	RegisterPlatformClock(ClockDomainMacOS, darwinHostClockNowNs)
}

func darwinHostClockNowNs() int64 {
	return int64(C.edzet_recorder_host_clock_now_ns())
}
