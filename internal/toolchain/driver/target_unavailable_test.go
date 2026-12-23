package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func TestStdMemberUnavailableOnTarget(t *testing.T) {
	cases := []struct {
		name, triple, sys, src string
		want                   []string
	}{
		{"function", "wasm32-freestanding", "", "import arch from std/arch\nexport(C) {\n    pub fn f() -> u64 {\n        arch.rdtsc()\n    }\n}\n",
			[]string{"package `std/arch` has no visible `rdtsc`", "`arch.rdtsc` is not available on target wasm32-freestanding; declared only for amd64"}},
		{"function on another arch", "aarch64-freestanding", "", "import arch from std/arch\nexport(C) {\n    pub fn f() -> u64 {\n        arch.rdtsc()\n    }\n}\n",
			[]string{"`arch.rdtsc` is not available on target aarch64-freestanding; declared only for amd64"}},
		{"method", "x86_64-freestanding", "", "import greet from unavailable/greet\nexport(C) {\n    pub fn f() -> i32 {\n        greet.Greeter {}.hello()\n    }\n}\n",
			[]string{"`Greeter` has no field or method `hello`", "`greet.Greeter.hello` is not available on target x86_64-freestanding; declared only for targets with an operating system"}},
		{"package on freestanding keeps the platform code", "x86_64-freestanding", "", "import proc from std/proc\nexport(C) {\n    pub fn f() -> i32 {\n        1\n    }\n}\n",
			[]string{"E920", "`std/proc` is not available on a freestanding target", "`std/proc` is not available on target x86_64-freestanding; declared only for targets with an operating system"}},
		{"package on uefi", "x86_64-uefi", "", "import sys from std/sys\nexport(C) {\n    pub fn f() -> i32 {\n        1\n    }\n}\n",
			[]string{"E920", "`std/sys` is not available on a freestanding target"}},
		{"package with --sys none keeps its code", "x86_64-linux-musl", "none", "import proc from std/proc\nexport(C) {\n    pub fn f() -> i32 {\n        1\n    }\n}\n",
			[]string{"E927", "`std/proc` is not available with `--sys none`", "`std/proc` is not available with `--sys none`; declared only for targets with an operating system"}},
		{"package with --sys none and a clock", "x86_64-linux-musl", "none", "import clock from std/random/clock\nexport(C) {\n    pub fn f() -> i32 {\n        1\n    }\n}\n",
			[]string{"E927", "`std/random/clock` is not available with `--sys none`"}},
		{"posix package on windows", "x86_64-windows-gnu", "", "import sys from std/sys\nexport(C) {\n    pub fn f() -> i32 {\n        1\n    }\n}\n",
			[]string{"package `std/sys` not found", "`std/sys` is not available on target x86_64-windows-gnu; declared only for android, darwin, freebsd, ios, linux, netbsd, openbsd"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := checkOnTarget(t, c.triple, c.sys, c.src)
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("diagnostics lack %q:\n%s", w, out)
				}
			}
		})
	}
}

func TestStdMemberAvailableOnTarget(t *testing.T) {
	t.Parallel()
	src := "import arch from std/arch\nimport sys from std/sys\nexport(C) {\n    pub fn f() -> u64 {\n        let _ = sys.call0(39)\n        arch.rdtsc()\n    }\n}\n"
	if out := checkOnTarget(t, "x86_64-linux-musl", "", src); strings.Contains(out, "error") {
		t.Fatalf("a target that declares the members must check cleanly:\n%s", out)
	}
}

func checkOnTarget(t *testing.T, triple, sys, src string) string {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"unavailable\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	os.MkdirAll(filepath.Join(root, "greet"), 0o755)
	os.WriteFile(filepath.Join(root, "greet", "greet.kg"), []byte("pub type Greeter = {}\n"), 0o644)
	os.WriteFile(filepath.Join(root, "greet", "greet_hosted.kg"), []byte("pub fn Greeter.hello(self) -> i32 {\n    1\n}\n"), 0o644)
	target, err := buildconfig.ParseTarget(testCompiler(), triple, sys)
	if err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	res, err := driver.Check(m)
	if err != nil {
		t.Fatal(err)
	}
	return res.Render()
}

func TestUserPosixSuffixIsNotReserved(t *testing.T) {
	for _, triple := range []string{"x86_64-linux-musl", "x86_64-windows-gnu", "wasm32-wasi", "x86_64-freestanding", "x86_64-uefi"} {
		t.Run(triple, func(t *testing.T) {
			t.Parallel()
			src := "import foo from unavailable/foo\nexport(C) {\n    pub fn f() -> i32 {\n        foo.helper()\n    }\n}\n"
			root := t.TempDir()
			os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"unavailable\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
			os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
			os.MkdirAll(filepath.Join(root, "foo"), 0o755)
			os.WriteFile(filepath.Join(root, "foo", "foo_posix.kg"), []byte("pub fn helper() -> i32 {\n    3\n}\n"), 0o644)
			target, err := buildconfig.ParseTarget(testCompiler(), triple, "")
			if err != nil {
				t.Fatal(err)
			}
			std, _ := filepath.Abs("../../../std")
			m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
			if err != nil {
				t.Fatal(err)
			}
			res, err := driver.Check(m)
			if err != nil {
				t.Fatal(err)
			}
			if res.HasErrors() {
				t.Fatalf("a user file named *_posix.kg must load on every target:\n%s", res.Render())
			}
		})
	}
}
