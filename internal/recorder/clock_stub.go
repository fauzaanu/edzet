//go:build !darwin || !cgo

package recorder

import "time"

var clockEpoch = time.Now()

func init() {
	RegisterPlatformClock(ClockDomainMonotonic, func() int64 {
		return time.Since(clockEpoch).Nanoseconds()
	})
}
