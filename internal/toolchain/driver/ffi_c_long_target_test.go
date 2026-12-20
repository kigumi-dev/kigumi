package driver_test

import (
	"os"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

// ffi.c_long and ffi.c_ulong are as wide as the C long the header importer assumes for the target.
func TestFFICLongWidthPerTarget(t *testing.T) {
	t.Parallel()
	std, _ := filepath.Abs("../../../std")
	for _, tc := range []struct{ target, signed, unsigned string }{
		{"x86_64-linux-musl", "i64", "u64"},
		{"aarch64-macos", "i64", "u64"},
		{"riscv64-linux-musl", "i64", "u64"},
		{"x86_64-windows-gnu", "i32", "u32"},
		{"x86-linux-musl", "i32", "u32"},
		{"wasm32-wasi", "i32", "u32"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"clong\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
			src := "import ffi from std/ffi\n\nfn width(a: ffi.c_long, b: ffi.c_ulong) -> " + tc.signed + " {\n    let n: " + tc.unsigned + " = b\n    a\n}\n"
			os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
			target, err := buildconfig.ParseTarget(testCompiler(), tc.target, "")
			if err != nil {
				t.Fatal(err)
			}
			m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
			if err != nil {
				t.Fatal(err)
			}
			res, err := driver.Check(m)
			if err != nil {
				t.Fatal(err)
			}
			if res.HasErrors() {
				t.Fatalf("c_long should be %s and c_ulong %s on %s:\n%s", tc.signed, tc.unsigned, tc.target, res.Render())
			}
		})
	}
}
