package driver_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

// TestArtifactDirNormalization covers accepted artifact directory spellings:
// ".", "./cmd/app" and "cmd//app" all resolve to the same canonical package
// directory in buildArtifact and plan artifact facts.
func TestArtifactDirNormalization(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", "Module {\n    name: \"dirnorm\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	write("cmd/app/main.kg", "print \"dir ok\"\n")
	std, _ := filepath.Abs("../../../std")
	for _, dir := range []string{".", "./cmd/app", "cmd//app"} {
		program := "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n" +
			"    let a = b.executable(\"app\", \"" + dir + "\", b.request().target())?\n}\n"
		out := t.TempDir()
		if testCompiler().CCompiler() != nil {
			if err := buildWith(t, root, out, program); err != nil {
				t.Fatalf("dir %q build: %v", dir, err)
			}
			got, err := exec.Command(filepath.Join(out, "app")).Output()
			if err != nil || string(got) != "dir ok\n" {
				t.Fatalf("dir %q output = %q, %v", dir, got, err)
			}
		} else {
			// The plan still exercises scriptUnder and RootDirs without a C compiler.
			if err := os.WriteFile(filepath.Join(root, "build.kg"), []byte(program), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
		if err != nil || !ok {
			t.Fatalf("dir %q load: %v %v", dir, ok, err)
		}
		g, err := p.Run(buildconfig.HostTarget(), nil, out)
		if err != nil {
			t.Fatal(err)
		}
		rg, err := driver.ResolveGraph(testCompiler(), g, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, stats := driver.PlanJSONWithStats(rg, p)
		if len(stats.EntryErrors) != 0 {
			t.Fatalf("dir %q plan entry errors: %q", dir, stats.EntryErrors)
		}
	}
}
