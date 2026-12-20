package driver_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

const cAliasSource = `import ffi from std/ffi

extern(C) {
    fn k_char() -> ffi.c_char
    fn k_schar() -> ffi.c_schar
    fn k_uchar() -> ffi.c_uchar
    fn k_short() -> ffi.c_short
    fn k_ushort() -> ffi.c_ushort
    fn k_int() -> ffi.c_int
    fn k_long() -> ffi.c_long
    fn k_longlong() -> ffi.c_longlong
    fn k_ulonglong() -> ffi.c_ulonglong
}

fn probe() -> Bool {
    let c: %s = unsafe { k_char() }
    let sc: i8 = unsafe { k_schar() }
    let uc: u8 = unsafe { k_uchar() }
    let i: i32 = unsafe { k_int() }
    let l: %s = unsafe { k_long() }
    let s: i16 = unsafe { k_short() }
    let us: u16 = unsafe { k_ushort() }
    let ll: i64 = unsafe { k_longlong() }
    let ull: u64 = unsafe { k_ulonglong() }
    i == i && l == l && c == c && sc == sc && uc == uc && s == s && us == us && ll == ll && ull == ull
}

print "${probe()}"
`

// Every c_* alias has the width and signedness the header importer assumes for the target.
func TestFFICAliasesPerTarget(t *testing.T) {
	t.Parallel()
	std, _ := filepath.Abs("../../../std")
	for _, tc := range []struct{ target, char, long string }{
		{"x86_64-linux-musl", "i8", "i64"},
		{"aarch64-linux-musl", "u8", "i64"},
		{"aarch64-macos", "i8", "i64"},
		{"riscv64-linux-musl", "u8", "i64"},
		{"x86_64-windows-gnu", "i8", "i32"},
		{"aarch64-windows-msvc", "i8", "i32"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"calias\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
			src := strings.Replace(strings.Replace(cAliasSource, "%s", tc.char, 1), "%s", tc.long, 1)
			os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
			target, err := buildconfig.ParseTarget(testCompiler(), tc.target, "")
			if err != nil {
				t.Fatal(err)
			}
			m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			ir, ok, err := driver.Compile(m, &stderr)
			if err != nil || !ok {
				t.Fatalf("compile: %v\n%s", err, stderr.String())
			}
			want := map[string]string{
				"k_char": "i8", "k_schar": "i8", "k_uchar": "i8", "k_short": "i16", "k_ushort": "i16",
				"k_int": "i32", "k_long": tc.long, "k_longlong": "i64", "k_ulonglong": "i64",
			}
			for fn, width := range want {
				if decl := externDecl(ir, fn); !strings.Contains(decl, " "+width+" @"+fn) {
					t.Errorf("%s on %s should return %s, declared as %q", fn, tc.target, width, decl)
				}
			}
		})
	}
}

func externDecl(ir, fn string) string {
	for _, line := range strings.Split(ir, "\n") {
		if strings.HasPrefix(line, "declare ") && strings.Contains(line, "@"+fn+"(") {
			return line
		}
	}
	return ""
}
