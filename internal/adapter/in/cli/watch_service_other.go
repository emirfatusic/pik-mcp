//go:build !linux && !darwin

package cli

import "runtime"

func newPlatformWatchServiceDriver() watchServiceDriver {
	return &fallbackWatchServiceDriver{goos: runtime.GOOS}
}
