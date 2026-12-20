package driver_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/policy"
)

func sourceGraph(t *testing.T, root string) (*driver.BuildProgram, *driver.ResolvedGraph) {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Policy: policy.Release()})
	if err != nil || !ok {
		t.Fatalf("plan load: %v %v", ok, err)
	}
	g, err := p.Run(buildconfig.HostTarget(), nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rg, err := driver.ResolveGraph(testCompiler(), g, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p, rg
}

func sourcePlanInputs(t *testing.T, root string) []driver.NativeInput {
	t.Helper()
	p, rg := sourceGraph(t, root)
	raw, stats := driver.PlanJSONWithStats(rg, p)
	if len(stats.EntryErrors) != 0 || !strings.Contains(raw, `"compilerInputs"`) || !strings.Contains(raw, `"runtimeInputs"`) || !strings.Contains(raw, `"nativeDigest"`) {
		t.Fatalf("plan: %+v\n%s", stats, raw)
	}
	var plan struct {
		Artifacts []struct{ Native []driver.NativeInput }
	}
	if err := json.Unmarshal([]byte(raw), &plan); err != nil || len(plan.Artifacts) != 1 {
		t.Fatalf("plan: %v\n%s", err, raw)
	}
	return plan.Artifacts[0].Native
}

func sourceBuildError(t *testing.T, root string) error {
	t.Helper()
	m := nativeScopeLoad(t, root, driver.LoadOptions{})
	var stderr bytes.Buffer
	ok, err := driver.BuildWith(m, filepath.Join(t.TempDir(), "app"), &stderr, driver.BuildOptions{})
	if err == nil && !ok {
		return fmt.Errorf("%s", &stderr)
	}
	return err
}

func TestSourceLanguageArtifactConflict(t *testing.T) {
	compiler := sourceCompiler(t, "g++")
	root := t.TempDir()
	nativeScopeFile(t, root, "mod.kg", fmt.Sprintf(`Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Source { cxx: "shared.cpp", package: "a", compiler: %q, cxx_std: "c++17", cxx_runtime: "libstdc++" }
Source { cxx: "shared.cpp", package: "b", compiler: %q, cxx_std: "c++20", cxx_runtime: "libstdc++" }
`, compiler, compiler))
	nativeScopeFile(t, root, "shared.cpp", "")
	for _, name := range []string{"a", "b"} {
		nativeScopeFile(t, root, name+"/pkg.kg", "pub fn value() -> Int { 1 }\n")
		nativeScopeFile(t, root, "cmd/"+name+"/main.kg", "import p from app/"+name+"\nprint \"${p.value()}\"\n")
	}
	nativeScopeFile(t, root, "build.kg", `import build from std/build
fn configure(b: build.Builder) -> Void! {
 let a = b.executable("a", "cmd/a", b.request().target())?
 let bb = b.executable("b", "cmd/b", b.request().target())?
 a.uses(bb)
}
`)
	p, rg := sourceGraph(t, root)
	_, stats := driver.PlanJSONWithStats(rg, p)
	if len(stats.EntryErrors) != 1 || !strings.Contains(stats.EntryErrors[0], "conflicting language or compiler") {
		t.Fatalf("artifact conflict: %+v", stats)
	}
}
