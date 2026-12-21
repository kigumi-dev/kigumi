package driver_test

import (
	"os"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func TestBuildProgramCarriesRootPolicyToArtifacts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		target  string
		triple  string
		library bool
	}{
		{"request", "b.request().target()", "", false},
		{"host", "b.hostTarget()", "", false},
		{"explicit", "b.target(\"x86_64-freestanding\")", "x86_64-freestanding", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			write := func(rel, body string) {
				t.Helper()
				full := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("mod.kg", "Module {\n    name: \"policy\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
			write("main.kg", "print \"ok\"\n")
			method, name := "executable", "app"
			if tc.library {
				method, name = "library", "lib"
			}
			program := "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let a = b." + method + "(\"" + name + "\", \"\", " + tc.target + ")?\n}\n"
			write("build.kg", program)
			std, _ := filepath.Abs("../../../std")
			p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
			if err != nil || !ok {
				t.Fatalf("load: %v %v", ok, err)
			}
			request := buildconfig.HostTarget()
			request.Allocator = "none"
			request.Profile = "recoverable-only"
			request.BlockingExecutor = "isr"
			request.StrictStack = true
			request.StackBudgetKiB = 16
			g, err := p.Run(request, nil, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if len(g.Artifacts) != 1 {
				t.Fatalf("artifacts = %d, want 1", len(g.Artifacts))
			}
			gt := g.Artifacts[0].Target
			if gt.Triple != tc.triple || gt.Allocator != "none" || gt.Profile != "recoverable-only" || gt.BlockingExecutor != "isr" || !gt.StrictStack || gt.StackBudgetKiB != 16 {
				t.Fatalf("artifact target lost root policy: %+v", gt)
			}
			rg, err := driver.ResolveGraph(testCompiler(), g, nil)
			if err != nil {
				t.Fatal(err)
			}
			rt := rg.Targets[0]
			if rt.Allocator != "none" || rt.Profile != "recoverable-only" || rt.BlockingExecutor != "isr" || !rt.StrictStack || rt.StackBudgetKiB != 16 {
				t.Fatalf("resolved target lost root policy: %+v", rt)
			}
			if tc.triple != "" && rt.Triple != tc.triple {
				t.Fatalf("resolved triple = %q, want %q", rt.Triple, tc.triple)
			}
		})
	}
}
