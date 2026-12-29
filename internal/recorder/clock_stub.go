//go:build !darwin || !cgo

package recorder

import "time"

func init() {
	RegisterPlatformClock(ClockDomainMonotonic, func() int64 {
		return time.Now().UnixNano()
	})
}
