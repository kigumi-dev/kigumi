package driver_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func TestConsoleEntrylessLibraryPlan(t *testing.T) {
	t.Parallel()
	root, out := t.TempDir(), t.TempDir()
	sysroot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sysroot, "usr", "include"), 0o755); err != nil {
		t.Fatal(err)
	}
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
	write("mod.kg", "Module {\n    name: \"consolelib\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	write("lib.kg", "export(C) {\n    pub fn kg_console_probe() -> i32 {\n        1\n    }\n}\n")
	write("cmd/tool/main.kg", "print \"nested script\"\n")
	write("build.kg", "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let _ = b.library(\"consolelib\", \".\", b.target(\"aarch64-switch\"))?\n}\n")
	compiler := testCompiler()
	compiler.CacheDir = t.TempDir()
	compiler.Sysroot = sysroot
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: compiler, StdRoot: std})
	if err != nil || !ok {
		t.Fatalf("load build.kg: ok=%v err=%v", ok, err)
	}
	g, err := p.Run(buildconfig.HostTarget(), nil, out)
	if err != nil {
		t.Fatal(err)
	}
	rg, err := driver.ResolveGraph(compiler, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, stats := driver.PlanJSONWithStats(rg, p)
	if len(stats.EntryErrors) != 0 {
		t.Fatalf("plan entry errors: %q\n%s", stats.EntryErrors, raw)
	}
	var plan struct {
		Artifacts []struct {
			Name     string             `json:"name"`
			Kind     string             `json:"kind"`
			Resolved buildconfig.Target `json:"resolved"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, raw)
	}
	if len(plan.Artifacts) != 1 {
		t.Fatalf("artifacts = %d, want 1\n%s", len(plan.Artifacts), raw)
	}
	a := plan.Artifacts[0]
	if a.Name != "consolelib" || a.Kind != "library" || a.Resolved.OS != "switch" || a.Resolved.Sys != "sdk" {
		t.Fatalf("artifact = %+v, want consolelib library switch/sdk", a)
	}
}
