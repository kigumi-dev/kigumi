package driver_test

import (
	"encoding/json"
	"fmt"
	"kigumi/internal/devkit/hosttool"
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

func TestNativeConfigSysrootsUseCanonicalIdentity(t *testing.T) {
	root := t.TempDir()
	nativeScopeFile(t, root, "main.kg", "print 1\n")
	nativeScopeFile(t, root, "sample.pc", "Version: 1.0\n")
	nativeScopeFile(t, root, "sdk/include/value.h", "#define VALUE 1\n")
	nativeScopeFile(t, root, "other/include/value.h", "#define VALUE 2\n")
	sdk := filepath.Join(root, "sdk")
	real, err := filepath.EvalSymlinks(sdk)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "sdk-link")
	if err := os.Symlink(sdk, link); err != nil {
		t.Skip(err)
	}
	path := filepath.Join(root, "sample.pc")
	digest, err := pkgconfig.Digest(path)
	if err != nil {
		t.Fatal(err)
	}
	writeConfig := func(name, sysroot string) {
		t.Helper()
		record := pkgconfig.Record{
			SchemaVersion: 1,
			Tool:          pkgconfig.Input{Path: "/recorded/pkg-config", Digest: strings.Repeat("a", 64)},
			ToolVersion:   "1.0",
			Names:         []string{"sample"},
			Packages:      []pkgconfig.Package{{Name: "sample", Version: "1.0", Input: pkgconfig.Input{Path: path, Digest: digest}}},
			CFlags:        []string{"--sysroot=" + sysroot},
		}
		data, _ := json.Marshal(record)
		nativeScopeFile(t, root, name, string(data))
	}
	writeConfig("real.json", sdk)
	writeConfig("alias.json", link)
	writeConfig("other.json", filepath.Join(root, "other"))
	target, _ := buildconfig.ParseTarget(testCompiler(), "x86_64-linux", "")
	load := func(records ...string) (*driver.Module, error) {
		manifest := "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"
		for _, record := range records {
			manifest += fmt.Sprintf("Native { config: %q }\n", record)
		}
		nativeScopeFile(t, root, "mod.kg", manifest)
		return driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: mustStd(t), Target: target})
	}
	for _, order := range [][]string{{"real.json", "alias.json"}, {"alias.json", "real.json"}} {
		m, err := load(order...)
		if err != nil {
			t.Fatalf("%v: %v", order, err)
		}
		for _, input := range m.NativeInputs {
			if input.Kind == "native" && input.Sysroot != real {
				t.Fatalf("%v: sysroot %q, want %q", order, input.Sysroot, real)
			}
		}
	}
	if _, err := load("real.json", "other.json"); err == nil || !strings.Contains(err.Error(), "conflicting sysroots") {
		t.Fatalf("different sysroots: %v", err)
	}
}

func TestHeaderConfigSysrootCanonicalizesAndNormalizesFlag(t *testing.T) {
	if _, ok := hosttool.ManagedZig(testCompiler().Home); !ok {
		t.Skip("no zig")
	}
	root := t.TempDir()
	nativeScopeFile(t, root, "main.kg", "import c from c/sdk\nprint \"${c.SDK_VALUE}\"\n")
	nativeScopeFile(t, root, "sample.pc", "Version: 1.0\n")
	nativeScopeFile(t, root, "wrapper.h", "#include \"sdk/include/value.h\"\n")
	nativeScopeFile(t, root, "sdk/include/value.h", "#define SDK_VALUE 11\n")
	sdk := filepath.Join(root, "sdk")
	real, err := filepath.EvalSymlinks(sdk)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "sdk-link")
	if err := os.Symlink(sdk, link); err != nil {
		t.Skip(err)
	}
	path := filepath.Join(root, "sample.pc")
	digest, err := pkgconfig.Digest(path)
	if err != nil {
		t.Fatal(err)
	}
	record := pkgconfig.Record{
		SchemaVersion: 1,
		Tool:          pkgconfig.Input{Path: "/recorded/pkg-config", Digest: strings.Repeat("a", 64)},
		ToolVersion:   "1.0",
		Names:         []string{"sample"},
		Packages:      []pkgconfig.Package{{Name: "sample", Version: "1.0", Input: pkgconfig.Input{Path: path, Digest: digest}}},
		CFlags:        []string{"--sysroot=" + link},
	}
	data, _ := json.Marshal(record)
	nativeScopeFile(t, root, "native.json", string(data))
	nativeScopeFile(t, root, "mod.kg", fmt.Sprintf(`Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Header { path: "wrapper.h", package: "sdk", config: "native.json", sysroot: %q }
`, sdk))
	target, _ := buildconfig.ParseTarget(testCompiler(), "x86_64-linux", "")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: mustStd(t), Target: target})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, input := range m.NativeInputs {
		if input.Kind != "header" || input.Package != "c/sdk" {
			continue
		}
		found = true
		if input.Sysroot != real {
			t.Fatalf("header sysroot %q, want %q", input.Sysroot, real)
		}
	}
	if !found {
		t.Fatalf("header input missing: %+v", m.NativeInputs)
	}
}

func TestNativeConfigAddsMobileSysrootIncludes(t *testing.T) {
	root := t.TempDir()
	nativeScopeFile(t, root, "main.kg", "print 1\n")
	nativeScopeFile(t, root, "sample.pc", "Version: 1.0\n")
	sdk := filepath.Join(root, "sdk")
	if err := os.MkdirAll(filepath.Join(sdk, "usr", "include"), 0o755); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(sdk)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "sample.pc")
	digest, err := pkgconfig.Digest(path)
	if err != nil {
		t.Fatal(err)
	}
	record := pkgconfig.Record{
		SchemaVersion: 1,
		Tool:          pkgconfig.Input{Path: "/recorded/pkg-config", Digest: strings.Repeat("a", 64)},
		ToolVersion:   "1.0",
		Names:         []string{"sample"},
		Packages:      []pkgconfig.Package{{Name: "sample", Version: "1.0", Input: pkgconfig.Input{Path: path, Digest: digest}}},
		CFlags:        []string{"--sysroot=" + sdk},
	}
	data, _ := json.Marshal(record)
	nativeScopeFile(t, root, "sdk.json", string(data))
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Native { config: "sdk.json" }
`)
	target, err := buildconfig.ParseTarget(testCompiler(), "aarch64-linux-android26", "")
	if err != nil {
		t.Fatal(err)
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: mustStd(t), Target: target})
	if err != nil {
		t.Fatal(err)
	}
	wantInclude := "-I" + filepath.Join(real, "usr", "include")
	for _, input := range m.NativeInputs {
		if input.Kind != "native" {
			continue
		}
		if !strings.Contains(strings.Join(input.CFlags, "\n"), wantInclude) {
			t.Fatalf("mobile config sysroot cflags %q lack %q", input.CFlags, wantInclude)
		}
		return
	}
	t.Fatal("native config input missing")
}

func mustStd(t *testing.T) string {
	t.Helper()
	std, err := filepath.Abs("../../../std")
	if err != nil {
		t.Fatal(err)
	}
	return std
}
