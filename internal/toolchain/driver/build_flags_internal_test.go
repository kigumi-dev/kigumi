package driver

import (
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

func TestCodegenFlagsPerBuildMode(t *testing.T) {
	t.Parallel()
	host := buildconfig.Target{OS: "linux", Arch: "amd64", Sys: "posix"}
	armBare := buildconfig.Target{OS: "freestanding", Arch: "arm", Sys: "none"}
	for _, tc := range []struct {
		name    string
		target  buildconfig.Target
		sizeMin bool
		want    string
	}{
		{"default", host, false, "-O1"},
		{"bare arm drops unwind tables", armBare, false, "-O1 -fno-unwind-tables -fno-asynchronous-unwind-tables"},
		{"size-min", host, true, "-Os -flto -fno-unwind-tables -fno-asynchronous-unwind-tables"},
	} {
		if got := strings.Join(codegenFlags(tc.target, tc.sizeMin), " "); got != tc.want {
			t.Errorf("%s: codegenFlags = %q, want %q", tc.name, got, tc.want)
		}
	}
}
