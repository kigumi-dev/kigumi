package driver

import (
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/backend/llgen"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

func TestRuntimeObjectsAreCompiledOncePerFlagSet(t *testing.T) {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	o := buildconfig.CompilerOptions{Host: buildconfig.HostTarget(), CacheDir: t.TempDir(), Cwd: cwd, PathDirs: filepath.SplitList(os.Getenv("PATH")), Home: home}
	cc := o.CCompiler()
	if cc == nil || !link.IsZig(cc) {
		t.Skip("needs zig cc")
	}
	m := &Module{compiler: o}
	target := buildconfig.HostTarget()
	files := llgen.RuntimeFiles(target.Sys, target.OS)
	flags := append(append([]string{}, cc[1:]...), "-O1", "-DKIGUMI_ABI=\"x\"")
	src, err := stageRuntime(m, target, t.TempDir(), BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	first, err := runtimeObjects(m, cc, flags, src, files)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(first[0])
	if err != nil {
		t.Fatal(err)
	}
	again, err := runtimeObjects(m, cc, flags, src, files)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(again[0])
	if err != nil {
		t.Fatal(err)
	}
	if first[0] != again[0] || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("the second request rebuilt %s", first[0])
	}
	other, err := runtimeObjects(m, cc, append(flags, "-DKIGUMI_UNWIND"), src, files)
	if err != nil {
		t.Fatal(err)
	}
	if other[0] == first[0] {
		t.Fatalf("a different flag set shares %s", first[0])
	}
}

func TestRuntimeObjectKeyTracksEveryRuntimeByte(t *testing.T) {
	files := []llgen.RuntimeFile{{Name: "rt_core.c", Src: "a"}, {Name: "rt_adt.inc", Src: "b"}}
	cc := []string{"zig", "cc"}
	base := runtimeObjectKey("v", cc, []string{"-O1"}, files)
	files[1].Src = "c"
	if runtimeObjectKey("v", cc, []string{"-O1"}, files) == base {
		t.Fatal("changing an included file kept the key")
	}
	files[1].Src = "b"
	if runtimeObjectKey("w", cc, []string{"-O1"}, files) == base {
		t.Fatal("changing the compiler kept the key")
	}
}

func TestRuntimeObjectKeyTracksEveryFlag(t *testing.T) {
	files := []llgen.RuntimeFile{{Name: "rt_core.c", Src: "a"}}
	cc := []string{"zig", "cc"}
	base := runtimeObjectKey("v", cc, []string{"-O1", "-DKIGUMI_ABI=\"x\""}, files)
	for _, extra := range []string{"-DKIGUMI_FAULT_INJECT", "-DKIGUMI_RC_CHECK", "-fsanitize=thread", "-target", "-O2"} {
		if runtimeObjectKey("v", cc, []string{"-O1", "-DKIGUMI_ABI=\"x\"", extra}, files) == base {
			t.Errorf("%s left the key unchanged", extra)
		}
	}
	if runtimeObjectKey("v", cc, []string{"-O1", "-DKIGUMI_ABI=\"y\""}, files) == base {
		t.Error("another ABI fingerprint left the key unchanged")
	}
}
