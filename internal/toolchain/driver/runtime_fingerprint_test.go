package driver

import (
	"os"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

// TestRuntimeFingerprintCoversTargetAndLayout: two targets or two layout-changing CFLAGS never share a runtime fingerprint, while flags
// that leave the layout alone keep it, so mixing archives across them is E1880 and not a silent layout disagreement.
func TestRuntimeFingerprintCoversTargetAndLayout(t *testing.T) {
	t.Parallel()
	host := buildconfig.HostTarget()
	flags := []string{"KIGUMI_UNWIND"}
	base := runtimeFingerprint(host, flags, nil)

	other := buildconfig.HostTarget()
	other.Arch = "arm64"
	if runtimeFingerprint(other, flags, nil) == base {
		t.Error("another target must not share the runtime fingerprint")
	}
	if abiBase(other) == abiBase(host) {
		t.Error("another target must not share the ABI base")
	}
	for _, cflags := range [][]string{
		{"-fshort-enums"},
		{"-fshort-wchar"},
		{"-fpack-struct=1"},
		{"-m32"},
		{"-mabi=ilp32"},
		{"--sysroot", "/sdk/a"},
		{"-isysroot", "/sdk/b"},
	} {
		if runtimeFingerprint(host, flags, cflags) == base {
			t.Errorf("%v must move the runtime fingerprint", cflags)
		}
	}
	mobile := mustInternalTarget(t, "aarch64-linux-android26")
	for _, pair := range [][2][]string{
		{{"--sysroot", "/sdk/a"}, {"--sysroot", "/sdk/b"}},
		{{"-isysroot", "/sdk/a"}, {"-isysroot", "/sdk/b"}},
	} {
		if runtimeFingerprint(mobile, flags, pair[0]) == runtimeFingerprint(mobile, flags, pair[1]) {
			t.Errorf("different sysroots must not share a mobile runtime fingerprint: %v vs %v", pair[0], pair[1])
		}
		if runtimeFingerprint(host, flags, pair[0]) == runtimeFingerprint(host, flags, pair[1]) {
			t.Errorf("different sysroots must not share a runtime fingerprint: %v vs %v", pair[0], pair[1])
		}
	}
	for _, cflags := range [][]string{{"-O2"}, {"-Wall"}, {"-I/usr/include"}, {"-DFOO=1"}} {
		if got := runtimeFingerprint(host, flags, cflags); got != base {
			t.Errorf("%v must not move the runtime fingerprint, got %s want %s", cflags, got, base)
		}
	}
}

// TestTargetIdentityDistinguishesLayerAndProfiles pins that --sys none and
// hosted explicit triples, plus blocking/strict-stack/budget profiles, never
// share a target fingerprint or match each other's artifacts.
func TestTargetIdentityDistinguishesLayerAndProfiles(t *testing.T) {
	t.Parallel()
	o := buildconfig.CompilerOptions{Host: buildconfig.HostTarget()}
	hosted, err := buildconfig.ParseTarget(o, "x86_64-linux", "")
	if err != nil {
		t.Fatal(err)
	}
	bare, err := buildconfig.ParseTarget(o, "x86_64-linux", "none")
	if err != nil {
		t.Fatal(err)
	}
	if targetIdentity(hosted) == targetIdentity(bare) {
		t.Fatalf("hosted and --sys none share target identity %q", targetIdentity(hosted))
	}
	fpHosted, fpBare := CurrentFingerprint(hosted, ""), CurrentFingerprint(bare, "")
	if fpHosted.Target == fpBare.Target || fpHosted.AbiBase == fpBare.AbiBase {
		t.Fatalf("hosted and --sys none share fingerprint: %+v vs %+v", fpHosted, fpBare)
	}
	if reasons := ToolchainMatch(fpHosted, hosted); len(reasons) != 0 {
		t.Fatalf("hosted fingerprint did not match hosted target: %v", reasons)
	}
	if reasons := ToolchainMatch(fpHosted, bare); len(reasons) == 0 {
		t.Fatal("a hosted artifact matched a --sys none target")
	}
	if reasons := ToolchainMatch(fpBare, hosted); len(reasons) == 0 {
		t.Fatal("a --sys none artifact matched a hosted target")
	}
	base := targetIdentity(hosted)
	for name, change := range map[string]func(*buildconfig.Target){
		"blocking executor": func(t *buildconfig.Target) { t.BlockingExecutor = "isr" },
		"strict stack":      func(t *buildconfig.Target) { t.StrictStack = true },
		"stack budget":      func(t *buildconfig.Target) { t.StackBudgetKiB = 64 },
		"allocator":         func(t *buildconfig.Target) { t.Allocator = "none" },
		"profile":           func(t *buildconfig.Target) { t.Profile = "recoverable-only" },
	} {
		next := hosted
		change(&next)
		if targetIdentity(next) == base {
			t.Errorf("%s did not change target identity", name)
		}
		if CurrentFingerprint(next, "").AbiBase == CurrentFingerprint(hosted, "").AbiBase {
			t.Errorf("%s did not change abiBase", name)
		}
	}
}

// TestLinkedArtifactsResolvesLibraryFlags: an archive reached through -l is ABI-checked wherever the search path holds it, in the forms
// the driver passes through.
func TestLinkedArtifactsResolvesLibraryFlags(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lib := filepath.Join(dir, "libprobe.a")
	if err := os.WriteFile(lib, []byte("archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "libdecoy.a"), []byte("archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Module{}
	for _, flags := range [][]string{
		{"-L" + dir, "-lprobe"},
		{"-L", dir, "-l", "probe"},
		{"-Wl,-L" + dir, "-Wl,-lprobe"},
		{"-Wl,-L," + dir + ",-lprobe"},
		{"-Wl,--library-path=" + dir, "-lprobe"},
		{filepath.Join(other, "libdecoy.a"), "-L" + dir, "-lprobe"},
	} {
		got := linkedArtifacts(m, flags, nil)
		found := false
		for _, p := range got {
			if p == lib {
				found = true
			}
		}
		if !found {
			t.Errorf("%v: linkedArtifacts = %v, want it to contain %s", flags, got, lib)
		}
	}
	// A library no -L directory holds (a system -lm, say) is not this build's to inspect.
	if got := linkedArtifacts(m, []string{"-lm"}, nil); len(got) != 0 {
		t.Errorf("an unresolved -l must add nothing, got %v", got)
	}
	// The first directory holding the archive wins, as it does for ld.
	near := t.TempDir()
	nearLib := filepath.Join(near, "libprobe.a")
	if err := os.WriteFile(nearLib, []byte("near"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := linkedArtifacts(m, []string{"-L" + near, "-L" + dir, "-lprobe"}, nil)
	if len(got) != 1 || got[0] != nearLib {
		t.Errorf("linkedArtifacts = %v, want just the first match %s", got, nearLib)
	}
}

func TestTargetIdentitySharedAcrossMobileSpellings(t *testing.T) {
	t.Parallel()
	for _, group := range [][]string{
		{"aarch64-linux-android", "aarch64-linux-android26", "aarch64-linux-android.26"},
		{"aarch64-ios", "aarch64-ios15.0", "aarch64-ios.15.0"},
	} {
		want := targetIdentity(mustInternalTarget(t, group[0]))
		for _, spelling := range group[1:] {
			if got := targetIdentity(mustInternalTarget(t, spelling)); got != want {
				t.Errorf("%s identity %q, want %q", spelling, got, want)
			}
		}
	}
}

func mustInternalTarget(t *testing.T, triple string) buildconfig.Target {
	t.Helper()
	target, err := buildconfig.TargetFromTriple(triple, "")
	if err != nil {
		t.Fatal(err)
	}
	return target
}
