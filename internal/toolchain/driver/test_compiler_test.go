package driver_test

import (
	"os"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

func testCompilerAt(cwd string) buildconfig.CompilerOptions {
	o := testCompiler()
	o.Cwd = cwd
	return o
}

// testCCArgv, when set by a test that cannot run in parallel, replaces the managed zig as the C compiler.
var testCCArgv []string

// requireZig skips a test that needs what only zig provides: compiler-rt for a
// freestanding archive, COFF for UEFI, the wasm32-wasi libc, a static musl, or
// lld.
func requireZig(t *testing.T) {
	t.Helper()
	if testCompiler().CCompiler() == nil {
		t.Skip("no managed zig in the store")
	}
}

func testCompiler() buildconfig.CompilerOptions {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	return buildconfig.CompilerOptions{Host: buildconfig.HostTarget(), CacheDir: cache, Cwd: cwd, PathDirs: filepath.SplitList(os.Getenv("PATH")), Home: home, CC: os.Getenv("KIGUMI_CC"), CCompilerArgv: testCCArgv}
}
