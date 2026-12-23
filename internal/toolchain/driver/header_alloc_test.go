package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

// `alloc: "none"` on a Header record is how an imported C declaration states, like `@alloc(none)`, that the call does not allocate.
func TestHeaderImportCarriesTheAllocFact(t *testing.T) {
	requireZig(t)
	for name, tc := range map[string]struct{ field, want string }{
		"marked":   {"    alloc: \"none\"\n", ""},
		"unmarked": {"", "imported from a C header, needs `alloc: \"none\"` on its `Header` record"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
			mod := "Module {\n    name: \"hdralloc\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n\nHeader {\n    path: \"probe.h\"\n    package: \"probe\"\n" + tc.field + "}\n"
			main := "import probe from c/probe\n\nfn main() {\n    unsafe {\n        probe.probe_putc(65)\n    }\n}\n"
			for file, src := range map[string]string{"mod.kg": mod, "probe.h": "void probe_putc(unsigned char c);\n", "main.kg": main} {
				if err := os.WriteFile(filepath.Join(root, file), []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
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
			out := res.Render()
			if tc.want == "" && res.HasErrors() || tc.want != "" && !strings.Contains(out, tc.want) {
				t.Fatalf("want %q, got:\n%s", tc.want, out)
			}
		})
	}
}
