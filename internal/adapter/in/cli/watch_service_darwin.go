//go:build darwin

package cli

func newPlatformWatchServiceDriver() watchServiceDriver {
	return &launchdWatchServiceDriver{}
}
