package driver

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

func TestSysrootFlagsByTargetOS(t *testing.T) {
	t.Parallel()
	cases := []struct {
		target buildconfig.Target
		path   string
		want   []string
	}{
		{buildconfig.Target{OS: "android", Arch: "arm64"}, "/ndk/sysroot", []string{"--sysroot", "/ndk/sysroot", "-I/ndk/sysroot/usr/include"}},
		{buildconfig.Target{OS: "ios", Arch: "arm64"}, "/iPhoneOS.sdk", []string{"-isysroot", "/iPhoneOS.sdk", "-I/iPhoneOS.sdk/usr/include"}},
		{buildconfig.Target{OS: "darwin", Arch: "arm64"}, "/MacOS.sdk", []string{"--sysroot", "/MacOS.sdk"}},
		{buildconfig.Target{OS: "linux", Arch: "amd64"}, "/sysroot", []string{"--sysroot", "/sysroot"}},
		{buildconfig.Target{OS: "windows", Arch: "amd64"}, "", nil},
	}
	for _, c := range cases {
		if got := sysrootFlags(c.target, c.path); !reflect.DeepEqual(got, c.want) {
			t.Errorf("sysrootFlags(%+v, %q) = %v, want %v", c.target, c.path, got, c.want)
		}
	}
	temp := t.TempDir()
	// Existing architecture and framework directories are included when present.
	if err := os.MkdirAll(filepath.Join(temp, "usr", "include", "aarch64-linux-android"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(temp, "System", "Library", "Frameworks"), 0o755); err != nil {
		t.Fatal(err)
	}
	android := buildconfig.Target{OS: "android", Arch: "arm64"}
	wantAndroid := []string{"--sysroot", temp, "-I" + filepath.Join(temp, "usr", "include"), "-I" + filepath.Join(temp, "usr", "include", "aarch64-linux-android")}
	if got := sysrootFlags(android, temp); !reflect.DeepEqual(got, wantAndroid) {
		t.Errorf("android sysroot flags with arch dir = %v, want %v", got, wantAndroid)
	}
	ios := buildconfig.Target{OS: "ios", Arch: "arm64"}
	wantIOS := []string{"-isysroot", temp, "-I" + filepath.Join(temp, "usr", "include"), "-F" + filepath.Join(temp, "System", "Library", "Frameworks")}
	if got := sysrootFlags(ios, temp); !reflect.DeepEqual(got, wantIOS) {
		t.Errorf("ios sysroot flags with framework dir = %v, want %v", got, wantIOS)
	}
	wantAndroidIncludes := []string{"-I" + filepath.Join(temp, "usr", "include"), "-I" + filepath.Join(temp, "usr", "include", "aarch64-linux-android")}
	if got := sysrootIncludeFlags(android, temp); !reflect.DeepEqual(got, wantAndroidIncludes) {
		t.Errorf("android sysroot include flags = %v, want %v", got, wantAndroidIncludes)
	}
	wantIOSIncludes := []string{"-I" + filepath.Join(temp, "usr", "include"), "-F" + filepath.Join(temp, "System", "Library", "Frameworks")}
	if got := sysrootIncludeFlags(ios, temp); !reflect.DeepEqual(got, wantIOSIncludes) {
		t.Errorf("ios sysroot include flags = %v, want %v", got, wantIOSIncludes)
	}
}

func TestWithCompilerSysrootKeepsExplicitFlag(t *testing.T) {
	t.Parallel()
	o := buildconfig.CompilerOptions{Sysroot: "/from-env"}
	android := buildconfig.Target{OS: "android", Arch: "arm64"}
	got := withCompilerSysroot(o, android, []string{"-O1"})
	want := []string{"--sysroot", "/from-env", "-I/from-env/usr/include", "-O1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("withCompilerSysroot = %v, want %v", got, want)
	}
	explicit := []string{"-isysroot", "/from-module"}
	if got := withCompilerSysroot(o, buildconfig.Target{OS: "ios", Arch: "arm64"}, explicit); !reflect.DeepEqual(got, explicit) {
		t.Errorf("explicit sysroot must win: got %v, want %v", got, explicit)
	}
	if got := withCompilerSysroot(buildconfig.CompilerOptions{}, android, []string{"-O1"}); !reflect.DeepEqual(got, []string{"-O1"}) {
		t.Errorf("empty sysroot must be a no-op: %v", got)
	}
	host := buildconfig.Target{OS: "linux", Arch: "amd64"}
	if got := withCompilerSysroot(o, host, []string{"-O1"}); !reflect.DeepEqual(got, []string{"-O1"}) {
		t.Errorf("KIGUMI_SYSROOT must not leak into a host target: %v", got)
	}
}

func TestCheckMobileSysroot(t *testing.T) {
	t.Parallel()
	android, err := buildconfig.TargetFromTriple("aarch64-linux-android26", "")
	if err != nil {
		t.Fatal(err)
	}
	host, err := buildconfig.TargetFromTriple("aarch64-linux", "")
	if err != nil {
		t.Fatal(err)
	}
	full := t.TempDir()
	if err := os.MkdirAll(filepath.Join(full, "usr", "include"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, flags := range map[string][]string{
		"unset":   nil,
		"missing": {"--sysroot", filepath.Join(full, "nope")},
		"empty":   {"--sysroot", t.TempDir()},
	} {
		err := checkMobileSysroot(android, flags)
		if err == nil || !strings.Contains(err.Error(), "KIGUMI_SYSROOT") {
			t.Errorf("%s: want a KIGUMI_SYSROOT diagnostic, got %v", name, err)
		}
	}
	if err := checkMobileSysroot(android, []string{"--sysroot", full}); err != nil {
		t.Errorf("valid sysroot rejected: %v", err)
	}
	if err := checkMobileSysroot(host, nil); err != nil {
		t.Errorf("non-mobile target needs no sysroot: %v", err)
	}
}
