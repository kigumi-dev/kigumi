package driver_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/native/pkgconfig"
	"kigumi/internal/toolchain/policy"
)

func TestNativeConfigPlanAndScope(t *testing.T) {
	root := t.TempDir()
	nativeScopeFile(t, root, "main.kg", "import a from app/a\nprint a.value()\n")
	nativeScopeFile(t, root, "a/a.kg", "pub fn value() -> Int { 1 }\n")
	nativeScopeFile(t, root, "b/b.kg", "pub fn value() -> Int { 2 }\n")
	nativeScopeFile(t, root, "sample.pc", "Version: 1.0\n")
	path := filepath.Join(root, "sample.pc")
	digest, err := pkgconfig.Digest(path)
	if err != nil {
		t.Fatal(err)
	}
	record := pkgconfig.Record{SchemaVersion: 1, Tool: pkgconfig.Input{Path: "/recorded/pkg-config", Digest: strings.Repeat("a", 64)}, ToolVersion: "1.0", Names: []string{"sample"}, Packages: []pkgconfig.Package{{Name: "sample", Version: "1.0", Input: pkgconfig.Input{Path: path, Digest: digest}}}, CFlags: []string{"-DFEATURE=5"}}
	save := func() {
		t.Helper()
		data, _ := json.Marshal(record)
		nativeScopeFile(t, root, "sdk.json", string(data))
	}
	save()
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Native { config: "sdk.json", package: "a", when: "linux" }
Native { config: "missing.json", package: "b" }
Native { config: "missing.json", when: "darwin" }
`)
	nativeScopeFile(t, root, "build.kg", `import build from std/build
fn configure(b: build.Builder) -> Void! { let app = b.executable("app", ".", b.request().target())? }
`)
	std, _ := filepath.Abs("../../../std")
	target, _ := buildconfig.ParseTarget(testCompiler(), "x86_64-linux", "")
	plan := func() string {
		t.Helper()
		p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Policy: policy.Release()})
		if err != nil || !ok {
			t.Fatalf("load: %v %v", ok, err)
		}
		graph, err := p.Run(target, nil, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := driver.ResolveGraph(testCompiler(), graph, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, stats := driver.PlanJSONWithStats(resolved, p)
		if len(stats.EntryErrors) != 0 || len(stats.ToolchainErrors) != 0 {
			t.Fatalf("%+v", stats)
		}
		if !strings.Contains(raw, "-DFEATURE=5") || !strings.Contains(raw, digest) || strings.Contains(raw, "missing.json") {
			t.Fatalf("%s", raw)
		}
		return raw
	}
	before := plan()
	record.CFlags = append(record.CFlags, "-DSECOND=1")
	save()
	if plan() == before {
		t.Fatal("recorded flags did not change plan")
	}
	nativeScopeFile(t, root, "main.kg", "import b from app/b\nprint b.value()\n")
	if _, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), Target: target}); err == nil || !strings.Contains(err.Error(), "missing.json") {
		t.Fatalf("reachable config: %v", err)
	}
	nativeScopeFile(t, root, "main.kg", "import a from app/a\nprint a.value()\n")
	nativeScopeFile(t, root, "sample.pc", "Version: 2.0\n")
	if _, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), Target: target}); err == nil || !strings.Contains(err.Error(), "changed or is missing") {
		t.Fatalf("stale metadata: %v", err)
	}
}

func TestNativeConfigRejectsEscapingSymlink(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	nativeScopeFile(t, root, "main.kg", "print 1\n")
	nativeScopeFile(t, root, "mod.kg", "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nNative { config: \"sdk.json\" }\n")
	nativeScopeFile(t, outside, "sdk.json", "{}")
	if err := os.Symlink(filepath.Join(outside, "sdk.json"), filepath.Join(root, "sdk.json")); err != nil {
		t.Skip(err)
	}
	if _, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()}); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("config symlink: %v", err)
	}
}

func TestNativeConfigUsesCombinedLibrarySearch(t *testing.T) {
	root := t.TempDir()
	nativeScopeFile(t, root, "main.kg", "print 1\n")
	nativeScopeFile(t, root, "sample.pc", "Version: 1.0\n")
	nativeScopeFile(t, root, "first/libsample.a", "first archive")
	nativeScopeFile(t, root, "second/libsample.a", "second archive")
	path := filepath.Join(root, "sample.pc")
	digest, err := pkgconfig.Digest(path)
	if err != nil {
		t.Fatal(err)
	}
	record := pkgconfig.Record{SchemaVersion: 1, Tool: pkgconfig.Input{Path: "/recorded/pkg-config", Digest: strings.Repeat("a", 64)}, ToolVersion: "1.0", Names: []string{"sample"}, Packages: []pkgconfig.Package{{Name: "sample", Version: "1.0", Input: pkgconfig.Input{Path: path, Digest: digest}}}, LDFlags: []string{"-L" + filepath.Join(root, "second"), "-lsample"}}
	data, _ := json.Marshal(record)
	nativeScopeFile(t, root, "sdk.json", string(data))
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Link { search: "first" }
Native { config: "sdk.json" }
`)
	module := nativeScopeLoad(t, root, driver.LoadOptions{})
	found := false
	for _, input := range module.NativeInputs {
		if input.Config == "" {
			continue
		}
		if len(input.Libraries) != 1 || input.Libraries[0].Path != filepath.Join(root, "first", "libsample.a") {
			t.Fatalf("wrong library identity: %+v", input)
		}
		found = true
	}
	if !found {
		t.Fatal("recorded config missing")
	}
}
