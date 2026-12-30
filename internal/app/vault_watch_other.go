//go:build !darwin && !linux && !windows

package app

import "errors"

var errOSWatchUnsupported = errors.New("native filesystem watch unsupported on this platform")

func newOSVaultWatcher(string) (osVaultWatcher, error) {
	return nil, errOSWatchUnsupported
}
