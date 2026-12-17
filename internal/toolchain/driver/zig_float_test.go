package driver_test

import (
	"os/exec"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/version"
	"kigumi/internal/toolchain/zig"
)

func buildZigFloatObject(t *testing.T, dir string) string {
	t.Helper()
	compiler := testCompiler()
	root, err := compiler.ZigStoreRoot("")
	if err != nil {
		t.Fatal(err)
	}
	// Sanitizer runs keep zig off PATH so clang instruments the C runtime.
	resolved := zig.ForModule(compiler.ToolLookup(), root, "", version.Zig)
	if resolved.Path == "" {
		t.Skip("needs zig to compile the Zig float runtime")
	}
	if resolved.Err != nil || resolved.Mismatch {
		t.Fatalf("resolve zig %s: version=%s error=%v", version.Zig, resolved.Version, resolved.Err)
	}
	src, err := filepath.Abs("../../backend/llgen/runtimegen/runtime/zig/rt_float.zig")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "rt_float.o")
	args := []string{"build-obj", "-OReleaseSafe", "-fno-compiler-rt", "-fno-stack-check", "-fstrip", "-fPIC", "-femit-bin=" + out, src}
	if out, err := exec.Command(resolved.Path, args...).CombinedOutput(); err != nil {
		t.Fatalf("build the Zig float runtime: %v\n%s", err, out)
	}
	return out
}
