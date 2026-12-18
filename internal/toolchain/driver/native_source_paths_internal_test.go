package driver

import (
	"debug/elf"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/native/link"
)

func TestSystemSourceCapturedWorkingDirectory(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("checks Linux object symbols")
	}
	for _, language := range []struct{ kind, compiler, source string }{
		{"cxx", "g++", `extern "C" long long captured_source(void) { return 42; }`},
		{"objc", "clang++", "@interface Probe\n@end\nlong long captured_source(void) { return 42; }"},
		{"objcxx", "clang++", "@interface Probe\n@end\nextern \"C\" long long captured_source(void) { return 42; }"},
	} {
		t.Run(language.kind, func(t *testing.T) {
			program, err := exec.LookPath(language.compiler)
			if err != nil {
				t.Skipf("%s required", language.compiler)
			}
			for _, root := range []struct{ name, path string }{{"module", "./module"}, {"current", "."}, {"spaces", "./module with spaces"}} {
				t.Run(root.name, func(t *testing.T) {
					cwd := t.TempDir()
					path := filepath.Join(root.path, "native", "value source")
					absolute := filepath.Join(cwd, path)
					if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(absolute, []byte(language.source), 0o644); err != nil {
						t.Fatal(err)
					}
					m := &Module{Sources: []string{path}, NativeInputs: []NativeInput{{
						Kind: language.kind, Path: path, Toolchain: &link.SourceToolchain{Program: program},
					}}}
					compiler := buildconfig.CompilerOptions{Cwd: cwd, PathDirs: filepath.SplitList(os.Getenv("PATH"))}
					objects, err := m.compileNativeSources(compiler, t.TempDir(), nil, BuildOptions{}, io.Discard)
					if err != nil || len(objects) != 1 {
						t.Fatalf("compile %q from captured cwd: %v %v", path, objects, err)
					}
					object, err := elf.Open(objects[0])
					if err != nil {
						t.Fatal(err)
					}
					defer object.Close()
					symbols, err := object.Symbols()
					if err != nil || !slices.ContainsFunc(symbols, func(s elf.Symbol) bool { return s.Name == "captured_source" }) {
						t.Fatalf("source symbol missing: %v", err)
					}
				})
			}
		})
	}
}
