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

const agreeHead = `extern(C) {
    @alloc(none)
    fn probe_on(c: u8)
}

type Loud = { pub n Int, pub m Int }

type Wrap[T] = { pub v T }

fn Wrap[T: Copy].peek(self) -> T {
    let c = self.v
    c
}

`

// `kigumi check` and `kigumi build` must give the same verdict under a profile; the verdict may not wait for the MIR stage only the build runs.
func TestCheckAndBuildAgreeUnderAllocatorNone(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want string
	}{
		"record field of T": {"fn body(n: Int) -> Int { let a = Wrap { v: Loud { n: n, m: 2 } }; a.peek().n }", "E959"},
		"scalar field of T": {"fn body(n: Int) -> Int { let a = Wrap { v: n }; a.peek() }", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			src := agreeHead + tc.body + "\n\nexport(C) {\n    pub fn entry(n: i64) -> i64 {\n        let r = body(1)\n        n\n    }\n}\n\nfn main() {}\n"
			os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"agree\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
			os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
			target := buildconfig.HostTarget()
			target.Allocator = "none"
			m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std", Target: target})
			if err != nil {
				t.Fatal(err)
			}
			res, err := driver.Check(m)
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			_, ok, err := driver.Compile(m, &stderr)
			if err != nil {
				t.Fatal(err)
			}
			if res.HasErrors() == ok {
				t.Fatalf("check says errors=%v, build says ok=%v\n--- check\n%s--- build\n%s", res.HasErrors(), ok, res.Render(), stderr.String())
			}
			if tc.want != "" && (!strings.Contains(res.Render(), tc.want) || !strings.Contains(stderr.String(), tc.want)) {
				t.Fatalf("want %s from both\n--- check\n%s--- build\n%s", tc.want, res.Render(), stderr.String())
			}
		})
	}
}
