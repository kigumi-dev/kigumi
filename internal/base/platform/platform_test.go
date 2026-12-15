package platform_test

import (
	"testing"

	"kigumi/internal/base/platform"
)

func TestParseUntagged(t *testing.T) {
	if _, _, tagged := platform.Parse("main.kg"); tagged {
		t.Fatal("main.kg should carry no platform tag")
	}
}

func TestParseOS(t *testing.T) {
	os, arch, tagged := platform.Parse("net_linux.kg")
	if !tagged || os != "linux" || arch != "" {
		t.Fatalf("got os=%q arch=%q tagged=%v, want linux/\"\"/true", os, arch, tagged)
	}
}

func TestParseArch(t *testing.T) {
	os, arch, tagged := platform.Parse("util_arm64.kg")
	if !tagged || os != "" || arch != "arm64" {
		t.Fatalf("got os=%q arch=%q tagged=%v, want \"\"/arm64/true", os, arch, tagged)
	}
}

func TestParseOSArch(t *testing.T) {
	os, arch, tagged := platform.Parse("x_linux_arm64.kg")
	if !tagged || os != "linux" || arch != "arm64" {
		t.Fatalf("got os=%q arch=%q tagged=%v, want linux/arm64/true", os, arch, tagged)
	}
}

func TestParsePseudoNames(t *testing.T) {
	if os, _, tagged := platform.Parse("main_hosted.kg"); !tagged || os != "hosted" {
		t.Fatalf("got os=%q tagged=%v, want hosted/true", os, tagged)
	}
	if os, _, tagged := platform.Parse("main_bare.kg"); !tagged || os != "bare" {
		t.Fatalf("got os=%q tagged=%v, want bare/true", os, tagged)
	}
}

func TestParseAgreesWithFile(t *testing.T) {
	names := []string{"main.kg", "net_linux.kg", "util_arm64.kg", "x_linux_arm64.kg", "main_hosted.kg", "main_bare.kg", "main_test.kg", "c_long32.kg", "c_charsigned.kg", "c_charunsigned.kg"}
	targets := []struct{ os, arch string }{{"linux", "amd64"}, {"freestanding", "arm64"}, {"darwin", "arm64"}}
	for _, name := range names {
		_, _, tagged := platform.Parse(name)
		for _, tgt := range targets {
			wantTagged, _ := platform.File(name, tgt.os, tgt.arch)
			if tagged != wantTagged {
				t.Errorf("Parse(%q) tagged=%v disagrees with File(%q, %q, %q) tagged=%v", name, tagged, name, tgt.os, tgt.arch, wantTagged)
			}
		}
	}
}

func TestFileLongWidth(t *testing.T) {
	cases := []struct {
		os, arch string
		long     int
	}{
		{"linux", "amd64", 64}, {"darwin", "arm64", 64}, {"freestanding", "riscv64", 64},
		{"windows", "amd64", 32}, {"uefi", "arm64", 32}, {"linux", "386", 32}, {"wasi", "wasm32", 32}, {"linux", "arm", 32},
	}
	for _, c := range cases {
		_, is32 := platform.File("c_long32.kg", c.os, c.arch)
		_, is64 := platform.File("c_long64.kg", c.os, c.arch)
		if is32 != (c.long == 32) || is64 != (c.long == 64) {
			t.Errorf("%s/%s: long32=%v long64=%v, want a %d-bit long", c.os, c.arch, is32, is64, c.long)
		}
	}
}

func TestSmallAndStem(t *testing.T) {
	for name, want := range map[string]bool{"support_small.kg": true, "support_hosted.kg": false, "small.kg": false, "x_arm64.kg": false} {
		if got := platform.Small(name); got != want {
			t.Errorf("Small(%q) = %v", name, got)
		}
	}
	for name, want := range map[string]string{"support_small.kg": "support", "support_linux_amd64.kg": "support", "hw_amd64.kg": "hw", "foo_bar_small.kg": "foo_bar", "plain.kg": "plain"} {
		if got := platform.Stem(name); got != want {
			t.Errorf("Stem(%q) = %q, want %q", name, got, want)
		}
	}
}
