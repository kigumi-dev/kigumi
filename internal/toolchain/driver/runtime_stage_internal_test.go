package driver

import (
	"os"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

func TestStageRuntimeSharesOneDirPerContent(t *testing.T) {
	m := &Module{compiler: buildconfig.CompilerOptions{CacheDir: t.TempDir()}}
	target := buildconfig.HostTarget()
	a, err := stageRuntime(m, target, t.TempDir(), BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := stageRuntime(m, target, t.TempDir(), BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("runtime staged twice: %s and %s", a, b)
	}
	if _, err := os.Stat(filepath.Join(a, "zig", "rt_float.zig")); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	c, err := stageRuntime(m, target, tmp, BuildOptions{pinCompDir: true})
	if err != nil {
		t.Fatal(err)
	}
	if c != tmp {
		t.Fatalf("a reproducible build staged outside its build dir: %s", c)
	}
}
