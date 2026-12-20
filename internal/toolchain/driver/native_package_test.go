package driver_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func nativeScopeFile(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func nativeScopeLoad(t *testing.T, root string, opts driver.LoadOptions) *driver.Module {
	t.Helper()
	opts.Compiler = testCompiler()
	var err error
	opts.StdRoot, err = filepath.Abs("../../../std")
	if err != nil {
		t.Fatal(err)
	}
	m, err := driver.LoadModule(root, opts)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func nativeScopeSources(root string, m *driver.Module) []string {
	var out []string
	for _, file := range m.Sources {
		rel, _ := filepath.Rel(root, file)
		out = append(out, filepath.ToSlash(rel))
	}
	return out
}

func TestNativePackageReachability(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { c: "native/a", package: "a" }
Source { c: "missing.c", package: "b" }
Source { c: "native/b", package: "b" }
Link { library: "missing_b", search: "absent", package: "b" }
Source { c: "common.c" }
Source { c: "common.c", package: "a" }
Link { library: "m" }
Link { library: "m", package: "a" }
Source { c: "root.c", package: "." }
`)
	nativeScopeFile(t, root, "main.kg", "import a from app/a\nprint \"${a.value()}\"\n")
	nativeScopeFile(t, root, "a/a.kg", "pub fn value() -> Int { 1 }\n")
	nativeScopeFile(t, root, "b/b.kg", "pub fn value() -> Int { 2 }\n")
	nativeScopeFile(t, root, "native/a/a.c", "")
	nativeScopeFile(t, root, "native/a/a_linux.c", "")
	nativeScopeFile(t, root, "native/a/a_darwin.c", "")
	nativeScopeFile(t, root, "native/b/notes.cpp", "")
	nativeScopeFile(t, root, "common.c", "")
	nativeScopeFile(t, root, "root.c", "")
	target, _ := buildconfig.ParseTarget(testCompiler(), "x86_64-linux", "")
	for _, deferred := range []bool{false, true} {
		m := nativeScopeLoad(t, root, driver.LoadOptions{Target: target, DeferParse: deferred})
		want := []string{"native/a/a.c", "native/a/a_linux.c", "common.c", "root.c"}
		if got := nativeScopeSources(root, m); !slices.Equal(got, want) {
			t.Fatalf("deferred %v: %v, want %v", deferred, got, want)
		}
		if len(m.Links) != 1 || m.Links[0].Library != "m" || len(m.Violations) != 0 || len(m.SourceWarnings) != 0 {
			t.Fatalf("inactive inputs leaked: links=%+v policy=%+v warnings=%+v", m.Links, m.Violations, m.SourceWarnings)
		}
	}
	nativeScopeFile(t, root, "main.kg", "import b from app/b\nprint \"${b.value()}\"\n")
	m := nativeScopeLoad(t, root, driver.LoadOptions{Target: target})
	if !slices.Contains(nativeScopeSources(root, m), "missing.c") || len(m.Links) != 2 || len(m.SourceWarnings) != 1 || len(m.Violations) != 1 {
		t.Fatalf("active inputs absent: %+v %+v %+v %+v", m.Sources, m.Links, m.SourceWarnings, m.Violations)
	}
}

func TestNativePackageTestRootsAndTargets(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { c: "a_linux.c", package: "a" }
Source { c: "a_darwin.m", package: "a" }
Source { asm: "start_amd64.S", package: "a" }
Source { c: "b.c", package: "b" }
`)
	nativeScopeFile(t, root, "a/a.kg", "pub fn value() -> Int { 1 }\n")
	nativeScopeFile(t, root, "a/a_test.kg", "import b from app/b\ntest \"value\" { assert b.value() == 2 }\n")
	nativeScopeFile(t, root, "b/b.kg", "pub fn value() -> Int { 2 }\n")
	for _, tc := range []struct {
		target string
		test   bool
		want   []string
	}{
		{"x86_64-linux", false, []string{"a_linux.c", "start_amd64.S"}},
		{"aarch64-macos", false, []string{"a_darwin.m"}},
		{"x86_64-linux", true, []string{"a_linux.c", "start_amd64.S", "b.c"}},
	} {
		target, err := buildconfig.ParseTarget(testCompiler(), tc.target, "")
		if err != nil {
			t.Fatal(err)
		}
		m := nativeScopeLoad(t, root, driver.LoadOptions{Target: target, Test: tc.test, RootDirs: []string{"a"}})
		if got := nativeScopeSources(root, m); !slices.Equal(got, tc.want) {
			t.Errorf("%s test=%v: %v want %v", tc.target, tc.test, got, tc.want)
		}
	}
}

func TestNativePackageDependencyAlias(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	app, dep := filepath.Join(root, "app"), filepath.Join(root, "dep")
	nativeScopeFile(t, app, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Require { name: "example.com/dep", version: "v0.1.0", alias: "d" }
`)
	nativeScopeFile(t, app, "mod.local.kg", `Replace { name: "example.com/dep", alias: "d", path: "../dep" }`)
	nativeScopeFile(t, app, "main.kg", "import a from d/a\nprint \"${a.value()}\"\n")
	nativeScopeFile(t, dep, "mod.kg", `Module { name: "example.com/dep" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { c: "a.c", package: "a" }
Source { c: "b.c", package: "b" }
Source { c: "c.c", package: "c" }
Link { library: "missing_b", package: "b" }
Source { c: "common.c" }
`)
	nativeScopeFile(t, dep, "a/a.kg", "import c from example.com/dep/c\npub fn value() -> Int { c.value() }\n")
	nativeScopeFile(t, dep, "b/b.kg", "pub fn value() -> Int { 2 }\n")
	nativeScopeFile(t, dep, "c/c.kg", "pub fn value() -> Int { 3 }\n")
	m := nativeScopeLoad(t, app, driver.LoadOptions{})
	if got, want := nativeScopeSources(dep, m), []string{"a.c", "c.c", "common.c"}; !slices.Equal(got, want) {
		t.Fatalf("sources %v want %v", got, want)
	}
	if len(m.Links) != 0 {
		t.Fatalf("inactive link: %+v", m.Links)
	}
	if m.NativeInputs[0].Module != "example.com/dep" || m.NativeInputs[0].Package != "d/a" {
		t.Fatalf("provenance: %+v", m.NativeInputs)
	}
	nativeScopeFile(t, app, "main.kg", "print \"plain\"\n")
	m = nativeScopeLoad(t, app, driver.LoadOptions{})
	if got := nativeScopeSources(dep, m); !slices.Equal(got, []string{"common.c"}) {
		t.Fatalf("module-wide input of unused dependency: %v", got)
	}
}

func TestNativePackageDirectoryDiagnostics(t *testing.T) {
	t.Parallel()
	for _, pkg := range []string{"missing", "empty", "nested", "nested/sub"} {
		t.Run(pkg, func(t *testing.T) {
			root := t.TempDir()
			nativeScopeFile(t, root, "mod.kg", fmt.Sprintf("Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nSource { c: \"a.c\", package: %q }\n", pkg))
			nativeScopeFile(t, root, "main.kg", "print 1\n")
			nativeScopeFile(t, root, "empty/readme", "empty")
			nativeScopeFile(t, root, "nested/mod.kg", "Module { name: \"nested\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
			nativeScopeFile(t, root, "nested/main.kg", "print 1\n")
			nativeScopeFile(t, root, "nested/sub/sub.kg", "pub fn value() -> Int { 1 }\n")
			_, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()})
			if err == nil || !strings.Contains(err.Error(), "package "+fmt.Sprintf("%q", pkg)) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestNativePackageInactiveBuild(t *testing.T) {
	if testCompiler().CCompiler() == nil {
		t.Skip("C compiler unavailable")
	}
	root := t.TempDir()
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { c: "a.c", package: "a" }
Source { c: "b.c", package: "b" }
`)
	nativeScopeFile(t, root, "a/a.kg", "pub fn value() -> Int { 1 }\n")
	nativeScopeFile(t, root, "b/b.kg", "pub fn value() -> Int { 2 }\n")
	nativeScopeFile(t, root, "a.c", "int scoped_a(void) { return 1; }\n")
	nativeScopeFile(t, root, "b.c", "#error scoped_b_selected\n")
	for _, pkg := range []string{"a", "b"} {
		nativeScopeFile(t, root, "main.kg", fmt.Sprintf("import x from app/%s\nprint \"${x.value()}\"\n", pkg))
		m := nativeScopeLoad(t, root, driver.LoadOptions{})
		var stderr bytes.Buffer
		ok, err := testBuild(m, filepath.Join(t.TempDir(), "app"), &stderr)
		if pkg == "a" && (err != nil || !ok) {
			t.Fatalf("inactive b affected build: %v %s", err, &stderr)
		}
		if pkg == "b" && (ok || !strings.Contains(stderr.String()+fmt.Sprint(err), "scoped_b_selected")) {
			t.Fatalf("active b did not fail: %v %v %s", ok, err, &stderr)
		}
	}
}

func TestNativePackageInactiveLink(t *testing.T) {
	needLinuxZig(t)
	root := t.TempDir()
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Link { library: "kigumi_missing_package_library", package: "b" }
`)
	for _, pkg := range []string{"a", "b"} {
		nativeScopeFile(t, root, pkg+"/pkg.kg", "pub fn value() -> Int { 1 }\n")
	}
	for _, pkg := range []string{"a", "b"} {
		nativeScopeFile(t, root, "main.kg", fmt.Sprintf("import x from app/%s\nprint \"${x.value()}\"\n", pkg))
		m := nativeScopeLoad(t, root, driver.LoadOptions{})
		var stderr bytes.Buffer
		var report driver.BuildReport
		ok, err := driver.BuildWith(m, filepath.Join(t.TempDir(), "app"), &stderr, driver.BuildOptions{Env: os.Environ(), Report: &report})
		if pkg == "a" && (!ok || err != nil || !report.Linkage.Static || len(report.NativeInputs) != 0) {
			t.Fatalf("inactive link affected build: %v %v %+v %s", ok, err, report, &stderr)
		}
		if pkg == "b" && (ok || !strings.Contains(fmt.Sprint(err)+stderr.String(), "kigumi_missing_package_library")) {
			t.Fatalf("active link did not fail: %v %v %s", ok, err, &stderr)
		}
	}
}
