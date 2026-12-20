package driver_test

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func TestNativePackageArtifactIsolation(t *testing.T) {
	if testCompiler().CCompiler() == nil {
		t.Skip("C compiler unavailable")
	}
	root, out := t.TempDir(), t.TempDir()
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { c: "a.c", package: "a" }
Source { c: "b.c", package: "b" }
Source { c: "c.c", package: "c" }
`)
	for _, pkg := range []string{"a", "b", "c"} {
		nativeScopeFile(t, root, pkg+"/pkg.kg", "pub fn value() -> Int { 1 }\n")
	}
	nativeScopeFile(t, root, "a.c", "int selected(void) { return 1; }\n")
	nativeScopeFile(t, root, "b.c", "int selected(void) { return 2; }\n")
	nativeScopeFile(t, root, "c.c", "int support(void) { return 3; }\n")
	nativeScopeFile(t, root, "cmd/a/main.kg", `import a from app/a
extern(C) {
 fn selected() -> i32
 fn support() -> i32
}
let first = unsafe { selected() }
let second = unsafe { support() }
print "${first}"
print "${second}"
`)
	nativeScopeFile(t, root, "cmd/b/main.kg", `import b from app/b
extern(C) { fn selected() -> i32 }
let first = unsafe { selected() }
print "${first}"
`)
	nativeScopeFile(t, root, "cmd/c/main.kg", "import c from app/c\nprint \"${c.value()}\"\n")
	nativeScopeFile(t, root, "build.kg", `import build from std/build
fn configure(b: build.Builder) -> Void! {
 let a = b.executable("a", "cmd/a", b.request().target())?
 let bb = b.executable("b", "cmd/b", b.request().target())?
 let c = b.executable("c", "cmd/c", b.request().target())?
 a.uses(c)
}
`)
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil || !ok {
		t.Fatalf("load: %v %v", ok, err)
	}
	g, err := p.Run(buildconfig.HostTarget(), nil, out)
	if err != nil {
		t.Fatal(err)
	}
	rg, err := driver.ResolveGraph(testCompiler(), g, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, stats := driver.PlanJSONWithStats(rg, p)
	if len(stats.EntryErrors) != 0 {
		t.Fatalf("plan errors: %v", stats.EntryErrors)
	}
	var plan struct {
		Artifacts []struct {
			Name   string
			Native []driver.NativeInput
		}
	}
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"a": {"a.c", "c.c"}, "b": {"b.c"}, "c": {"c.c"}}
	for _, a := range plan.Artifacts {
		var got []string
		for _, n := range a.Native {
			got = append(got, filepath.Base(n.Path))
			if n.Module != "app" || n.Package == "" {
				t.Errorf("missing provenance: %+v", n)
			}
		}
		if !slices.Equal(got, want[a.Name]) {
			t.Errorf("%s native %v want %v", a.Name, got, want[a.Name])
		}
	}
	var stderr bytes.Buffer
	reports := map[string]driver.BuildReport{}
	if err := driver.ExecuteGraph(p, rg, out, driver.ExecOptions{Reports: reports}, &stderr); err != nil {
		t.Fatalf("build: %v\n%s", err, &stderr)
	}
	for name, report := range reports {
		if len(report.NativeInputs) != len(want[name]) {
			t.Errorf("%s summary inputs: %+v", name, report.NativeInputs)
		}
	}
	for _, tc := range []struct{ name, want string }{{"a", "1\n3\n"}, {"b", "2\n"}} {
		got, err := exec.Command(filepath.Join(out, tc.name)).CombinedOutput()
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: %v %q, want %q", tc.name, err, got, tc.want)
		}
	}
}
