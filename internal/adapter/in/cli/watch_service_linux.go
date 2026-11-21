//go:build linux

package cli

func newPlatformWatchServiceDriver() watchServiceDriver {
	return &systemdWatchServiceDriver{}
}
