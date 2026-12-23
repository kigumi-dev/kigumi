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

func TestConsoleSuffixes(t *testing.T) {
	for _, c := range []struct{ name, os, arch string }{
		{"x_switch.kg", "switch", ""}, {"x_3ds.kg", "3ds", ""}, {"x_vita.kg", "vita", ""}, {"x_psp.kg", "psp", ""}, {"x_wiiu.kg", "wiiu", ""},
		{"x_mipsle.kg", "", "mipsle"}, {"x_ppc.kg", "", "ppc"}, {"x_vita_arm.kg", "vita", "arm"}, {"x_wiiu_ppc.kg", "wiiu", "ppc"},
	} {
		os, arch, tagged := platform.Parse(c.name)
		if !tagged || os != c.os || arch != c.arch {
			t.Errorf("Parse(%q) = %q, %q, %v; want %q, %q, true", c.name, os, arch, tagged, c.os, c.arch)
		}
	}
	targets := []struct{ os, arch string }{{"switch", "arm64"}, {"3ds", "arm"}, {"vita", "arm"}, {"psp", "mipsle"}, {"wiiu", "ppc"}}
	for i, tgt := range targets {
		for j, other := range targets {
			_, ok := platform.File("x_"+other.os+".kg", tgt.os, tgt.arch)
			if ok != (i == j) {
				t.Errorf("File(x_%s.kg, %s) = %v", other.os, tgt.os, ok)
			}
		}
	}
	if _, ok := platform.File("x_ppc.kg", "wiiu", "ppc"); !ok {
		t.Error("x_ppc.kg should match wiiu/ppc")
	}
	if _, ok := platform.File("x_vita_arm.kg", "3ds", "arm"); ok {
		t.Error("x_vita_arm.kg must not match 3ds/arm")
	}
}

// A console target takes the `bare` files, never the `hosted` ones: its std has no platform layer yet.
func TestConsoleIsBare(t *testing.T) {
	for _, os := range []string{"switch", "3ds", "vita", "psp", "wiiu"} {
		if _, ok := platform.File("x_bare.kg", os, "arm"); !ok {
			t.Errorf("%s should select bare files", os)
		}
		if _, ok := platform.File("x_hosted.kg", os, "arm"); ok {
			t.Errorf("%s must not select hosted files", os)
		}
	}
}

func TestConsoleLong32(t *testing.T) {
	for _, c := range []struct{ os, arch string }{{"switch", "arm64"}, {"3ds", "arm"}, {"vita", "arm"}, {"psp", "mipsle"}, {"wiiu", "ppc"}} {
		want := 32
		if c.arch == "arm64" {
			want = 64
		}
		if got := platform.LongBits(c.os, c.arch); got != want {
			t.Errorf("%s/%s long = %d bits, want %d", c.os, c.arch, got, want)
		}
	}
	if _, signed := platform.File("c_charsigned.kg", "vita", "arm"); !signed {
		t.Error("vita plain char is signed")
	}
	if _, ok := platform.File("c_charunsigned.kg", "3ds", "arm"); !ok {
		t.Error("3ds plain char is unsigned")
	}
}

func TestSmallAndStem(t *testing.T) {
	for name, want := range map[string]bool{"support_small.kg": true, "support_hosted.kg": false, "small.kg": false, "x_arm64.kg": false} {
		if got := platform.Small(name); got != want {
			t.Errorf("Small(%q) = %v", name, got)
		}
	}
	for name, want := range map[string]string{"support_small.kg": "support", "support_linux_amd64.kg": "support", "support_android.kg": "support", "support_ios.kg": "support", "hw_amd64.kg": "hw", "foo_bar_small.kg": "foo_bar", "plain.kg": "plain"} {
		if got := platform.Stem(name); got != want {
			t.Errorf("Stem(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestMobilePlatformSuffixes(t *testing.T) {
	t.Parallel()
	names := []string{"main_android.kg", "main_ios.kg", "x_ios_arm64.kg", "main_hosted.kg", "main_bare.kg"}
	targets := []struct{ os, arch string }{{"android", "arm64"}, {"android", "amd64"}, {"ios", "arm64"}, {"ios", "amd64"}}
	for _, name := range names {
		_, _, tagged := platform.Parse(name)
		for _, tgt := range targets {
			wantTagged, _ := platform.File(name, tgt.os, tgt.arch)
			if tagged != wantTagged {
				t.Errorf("Parse(%q) tagged=%v disagrees with File(%q, %q, %q) tagged=%v", name, tagged, name, tgt.os, tgt.arch, wantTagged)
			}
		}
	}
	if _, match := platform.File("main_android.kg", "ios", "arm64"); match {
		t.Error("_android must not match ios")
	}
	if _, match := platform.File("main_darwin.kg", "ios", "arm64"); match {
		t.Error("_darwin must not match ios")
	}
	if _, match := platform.File("main_ios.kg", "darwin", "arm64"); match {
		t.Error("_ios must not match darwin")
	}
	if _, match := platform.File("main_hosted.kg", "android", "arm64"); !match {
		t.Error("_hosted must match android")
	}
	if _, match := platform.File("main_hosted.kg", "ios", "arm64"); !match {
		t.Error("_hosted must match ios")
	}
	if _, match := platform.File("main_bare.kg", "android", "arm64"); match {
		t.Error("_bare must not match android")
	}
}
