package version

import (
	"os"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

func TestCurrentReportsRelease(t *testing.T) {
	p := Current()
	if p.Release != Release {
		t.Errorf("Release = %q, want %q", p.Release, Release)
	}
	if p.Commit == "" {
		t.Error("Commit must default to a non-empty placeholder, not \"\"")
	}
}

func TestWrapStampsFormatVersionAndKind(t *testing.T) {
	e := Wrap("widget", 3, map[string]int{"x": 1})
	if e.FormatVersion != 3 || e.Kind != "widget" {
		t.Errorf("Wrap: formatVersion=%d kind=%q", e.FormatVersion, e.Kind)
	}
	if e.Toolchain.Release != Release {
		t.Errorf("Wrap did not stamp the running release")
	}
}

func TestZigVersionFile(t *testing.T) {
	b, err := os.ReadFile("../../../ZIG_VERSION")
	if err != nil {
		t.Fatalf("read ZIG_VERSION: %v", err)
	}
	if got := strings.TrimSpace(string(b)); got != Zig {
		t.Errorf("ZIG_VERSION is %q, Zig constant is %q; keep them in sync", got, Zig)
	}
}

func TestDisplayNamesRelease(t *testing.T) {
	if got := Display(); got == "" || got[:len(Release)] != Release {
		t.Fatalf("Display() = %q, want it to start with %q", got, Release)
	}
}

func TestFromBuildInfoReadsVCSSettings(t *testing.T) {
	const rev = "0123456789abcdef0123456789abcdef01234567"
	settings := func(kv ...string) *debug.BuildInfo {
		info := &debug.BuildInfo{GoVersion: "go1.test"}
		for i := 0; i < len(kv); i += 2 {
			info.Settings = append(info.Settings, debug.BuildSetting{Key: kv[i], Value: kv[i+1]})
		}
		return info
	}
	tests := []struct {
		name string
		info *debug.BuildInfo
		want string
		time time.Time
	}{
		{"clean", settings("vcs.revision", rev, "vcs.time", "2026-12-16T09:30:00Z", "vcs.modified", "false"), "2026-12-16-0123456789ab", time.Date(2026, 12, 16, 9, 30, 0, 0, time.UTC)},
		{"dirty", settings("vcs.revision", rev, "vcs.time", "2026-12-16T23:30:00+09:00", "vcs.modified", "true"), "2026-12-16-0123456789ab-dirty", time.Date(2026, 12, 16, 14, 30, 0, 0, time.UTC)},
		{"no time", settings("vcs.revision", rev), "0123456789ab", time.Time{}},
		{"bad time", settings("vcs.revision", rev, "vcs.time", "yesterday"), "0123456789ab", time.Time{}},
		{"no vcs", settings(), "unknown", time.Time{}},
		{"no build info", nil, "unknown", time.Time{}},
	}
	for _, tc := range tests {
		p := fromBuildInfo(tc.info)
		if got := p.Label(); got != tc.want {
			t.Errorf("%s: Label() = %q, want %q", tc.name, got, tc.want)
		}
		if !p.CommitTime.Equal(tc.time) {
			t.Errorf("%s: CommitTime = %v, want %v", tc.name, p.CommitTime, tc.time)
		}
		if p.Compat != Toolchain {
			t.Errorf("%s: Compat = %q, want %q", tc.name, p.Compat, Toolchain)
		}
	}
}

func TestFromBuildInfoTag(t *testing.T) {
	if got := fromBuildInfo(&debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}}).Tag; got != "v0.1.0" {
		t.Errorf("Tag = %q, want v0.1.0", got)
	}
	if got := fromBuildInfo(&debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}).Tag; got != "" {
		t.Errorf("Tag = %q, want empty for a devel build", got)
	}
	old := buildTag
	buildTag = "v0.2.0"
	defer func() { buildTag = old }()
	if got := fromBuildInfo(&debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20260101000000-abcdef123456"}}).Tag; got != "v0.2.0" {
		t.Errorf("stamped Tag = %q, want v0.2.0", got)
	}
}
