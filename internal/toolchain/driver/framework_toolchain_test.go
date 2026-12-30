package driver

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

func TestToolchainImageTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix tool lookup fixture")
	}
	t.Setenv("KIGUMI_TEST_NO_CC", "")
	for _, compiler := range []string{"zig", "clang"} {
		t.Run(compiler, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range []string{compiler, "ld.lld", "lld-link", "llvm-objcopy"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			argv := []string{filepath.Join(dir, compiler)}
			if compiler == "zig" {
				argv = append(argv, "cc")
			}
			fd := toolchainDescriptor(buildconfig.CompilerOptions{PathDirs: []string{dir}, CCompilerArgv: argv}, "cache")
			for name, binary := range map[string]string{"ld": "ld.lld", "lld-link": "lld-link", "objcopy": "llvm-objcopy"} {
				tp, ok := fd.Tools[name]
				if !ok {
					t.Fatalf("missing tool %s", name)
				}
				if compiler == "zig" {
					command := name
					if name == "ld" {
						command = "ld.lld"
					}
					if tp.Path != filepath.Join(dir, "zig") || !reflect.DeepEqual(tp.Args, []string{command}) || !reflect.DeepEqual(tp.Env, []string{"ZIG_GLOBAL_CACHE_DIR=cache"}) {
						t.Fatalf("tool %s: %+v", name, tp)
					}
				} else if tp.Path != filepath.Join(dir, binary) || len(tp.Args) != 0 {
					t.Fatalf("tool %s: %+v", name, tp)
				}
			}
		})
	}
}
