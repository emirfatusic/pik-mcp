package version

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestInfoExplicitLDFlags(t *testing.T) {
	origVer, origCommit, origDate := Version, Commit, Date
	origRead := readBuildInfo
	t.Cleanup(func() {
		Version, Commit, Date = origVer, origCommit, origDate
		readBuildInfo = origRead
	})

	Version = "v1.4.2"
	Commit = "abc1234"
	Date = "2026-11-21T14:00:00Z"
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{
			Main: debug.Module{Version: "v9.9.9"},
		}, true
	}

	ver, commit, date := Info()
	if ver != "v1.4.2" || commit != "abc1234" || date != "2026-11-21T14:00:00Z" {
		t.Fatalf("Info() = (%q, %q, %q), want (v1.4.2, abc1234, 2026-11-21T14:00:00Z)", ver, commit, date)
	}
	if s := String(); !strings.Contains(s, "v1.4.2") || !strings.Contains(s, "abc1234") {
		t.Fatalf("String() = %q, expected version and commit", s)
	}
}

func TestInfoBuildInfoFallback(t *testing.T) {
	origVer, origCommit, origDate := Version, Commit, Date
	origRead := readBuildInfo
	t.Cleanup(func() {
		Version, Commit, Date = origVer, origCommit, origDate
		readBuildInfo = origRead
	})

	Version = "dev"
	Commit = "none"
	Date = "unknown"
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{
			Main: debug.Module{Version: "v2.1.0"},
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "1234567890abcdef"},
				{Key: "vcs.time", Value: "2026-11-21T12:34:56Z"},
			},
		}, true
	}

	ver, commit, date := Info()
	if ver != "v2.1.0" || commit != "1234567" || date != "2026-11-21T12:34:56Z" {
		t.Fatalf("Info() = (%q, %q, %q), want (v2.1.0, 1234567, 2026-11-21T12:34:56Z)", ver, commit, date)
	}
}

func TestInfoDevelFallbackIgnored(t *testing.T) {
	origVer, origCommit, origDate := Version, Commit, Date
	origRead := readBuildInfo
	t.Cleanup(func() {
		Version, Commit, Date = origVer, origCommit, origDate
		readBuildInfo = origRead
	})

	Version = "dev"
	Commit = "none"
	Date = "unknown"
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{
			Main: debug.Module{Version: "(devel)"},
		}, true
	}

	ver, commit, date := Info()
	if ver != "dev" || commit != "none" || date != "unknown" {
		t.Fatalf("Info() = (%q, %q, %q), want (dev, none, unknown)", ver, commit, date)
	}
}
