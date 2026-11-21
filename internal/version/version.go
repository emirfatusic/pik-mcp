package version

import (
	"fmt"
	"runtime/debug"
)

var (
	// Version is the semantic version injected at build time via -ldflags.
	Version = "dev"
	// Commit is the short git commit SHA injected at build time via -ldflags.
	Commit = "none"
	// Date is the UTC RFC3339 build timestamp injected at build time via -ldflags.
	Date = "unknown"
)

// readBuildInfo is overridden in tests to exercise runtime/debug fallback logic.
var readBuildInfo = debug.ReadBuildInfo

// Info returns the effective version, commit, and build date, falling back to
// Go module build info (e.g. `go install ...@vX.Y.Z`) when ldflags were not set.
func Info() (ver, commit, date string) {
	ver, commit, date = Version, Commit, Date
	if ver == "dev" {
		if bi, ok := readBuildInfo(); ok && bi != nil {
			if bi.Main.Version != "" && bi.Main.Version != "(devel)" {
				ver = bi.Main.Version
			}
			for _, s := range bi.Settings {
				switch s.Key {
				case "vcs.revision":
					if commit == "none" && s.Value != "" {
						if len(s.Value) > 7 {
							commit = s.Value[:7]
						} else {
							commit = s.Value
						}
					}
				case "vcs.time":
					if date == "unknown" && s.Value != "" {
						date = s.Value
					}
				}
			}
		}
	}
	return ver, commit, date
}

// String returns a human-readable single-line version banner.
func String() string {
	ver, commit, date := Info()
	return fmt.Sprintf("pik %s (commit %s, built %s)", ver, commit, date)
}
