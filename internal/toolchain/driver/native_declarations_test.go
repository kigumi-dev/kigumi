package driver_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/policy"
)

func TestNativeDeclarationsActiveInputs(t *testing.T) {
	root, sdk := t.TempDir(), t.TempDir()
	nativeScopeFile(t, sdk, "include/value.h", "#define VALUE 5\n")
	nativeScopeFile(t, root, "main.kg", "import a from app/a\nprint a.value()\n")
	nativeScopeFile(t, root, "a/a.kg", "pub fn value() -> Int { 1 }\n")
	nativeScopeFile(t, root, "b/b.kg", "pub fn value() -> Int { 2 }\n")
	manifest := fmt.Sprintf(`Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Native { package: "a", when: "linux", include: [%q], define: ["VALUE=4"], ldflags: ["-Wl,--export-dynamic"] }
Native { package: "b", include: ["absent"] }
Native { when: "darwin", include: ["absent"] }
Source { c: "absent.c", when: "darwin" }
Header { path: "absent.h", package: "unused", when: "darwin" }
Link { library: "missing", search: "absent", when: "darwin" }
`, filepath.ToSlash(filepath.Join(sdk, "include")))
	nativeScopeFile(t, root, "mod.kg", manifest)
	target, _ := buildconfig.ParseTarget(testCompiler(), "x86_64-linux", "")
	load := func() *driver.Module { return nativeScopeLoad(t, root, driver.LoadOptions{Target: target}) }
	m := load()
	if len(m.NativeInputs) != 1 || len(m.Violations) != 0 || len(m.NativeInputs[0].Inputs) != 1 || m.NativeInputs[0].Inputs[0].Digest == "" {
		t.Fatalf("%+v %+v", m.NativeInputs, m.Violations)
	}
	before := m.NativeInputs[0].Inputs[0].Digest
	nativeScopeFile(t, sdk, "include/value.h", "#define VALUE 6\n")
	if load().NativeInputs[0].Inputs[0].Digest == before {
		t.Fatal("SDK content change did not change its digest")
	}
	nativeScopeFile(t, root, "mod.kg", strings.ReplaceAll(manifest, `package: "a"`, `package: "b"`))
	if got := load(); len(got.NativeInputs) != 0 {
		t.Fatalf("unused declarations: %+v", got.NativeInputs)
	}
}

func TestNativeDeclarationsMissingAndConflictingSDK(t *testing.T) {
	for _, tc := range []struct{ name, records, want string }{
		{"include", `Native { include: ["absent"] }`, "native directory"},
		{"sysroot", `Native { sysroot: "absent" }`, "native directory"},
		{"conflict", `Native { sysroot: "sdk1" }
Native { sysroot: "sdk2" }`, "conflicting sysroots"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			nativeScopeFile(t, root, "main.kg", "fn main() -> Void! {}\n")
			nativeScopeFile(t, root, "sdk1/a.h", "")
			nativeScopeFile(t, root, "sdk2/a.h", "")
			nativeScopeFile(t, root, "mod.kg", "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"+tc.records)
			_, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%v", err)
			}
		})
	}
}

func TestNativeDeclarationsSDKContainment(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	nativeScopeFile(t, root, "main.kg", "fn main() -> Void! {}\n")
	nativeScopeFile(t, outside, "value.h", "#define VALUE 4\n")
	if err := os.Symlink(outside, filepath.Join(root, "include")); err != nil {
		t.Skip(err)
	}
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Native { include: ["include"] }`)
	if _, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()}); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("implicit external directory: %v", err)
	}
	nativeScopeFile(t, root, "mod.kg", fmt.Sprintf(`Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Native { include: [%q] }`, filepath.ToSlash(outside)))
	if _, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()}); err != nil {
		t.Fatal(err)
	}
}

func TestNativeDeclarationsPlanTargetsAndDigests(t *testing.T) {
	root := t.TempDir()
	nativeScopeFile(t, root, "main.kg", "fn main() -> Void! {}\n")
	nativeScopeFile(t, root, "sdk/value.h", "#define VALUE 4\n")
	nativeScopeFile(t, root, "frameworks/Cocoa.framework/Cocoa.tbd", "sdk identity")
	nativeScopeFile(t, root, "lib/libsample.a", "library identity")
	nativeScopeFile(t, root, "build.kg", `import build from std/build
fn configure(b: build.Builder) -> Void! { let app = b.executable("app", ".", b.request().target())? }
`)
	manifest := `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Native { package: ".", include: ["sdk"], define: ["FEATURE=1"] }
Link { package: ".", when: "linux", library: "sample", search: "lib", rpath: "$ORIGIN/lib" }
Link { package: ".", when: "darwin", framework: "Cocoa", frameworkSearch: "frameworks" }
`
	std, _ := filepath.Abs("../../../std")
	plan := func(target string) string {
		t.Helper()
		nativeScopeFile(t, root, "mod.kg", manifest)
		p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Policy: policy.Release()})
		if err != nil || !ok {
			t.Fatalf("load: %v %v", ok, err)
		}
		targetValue, err := buildconfig.ParseTarget(testCompiler(), target, "")
		if err != nil {
			t.Fatal(err)
		}
		g, err := p.Run(targetValue, nil, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		rg, err := driver.ResolveGraph(testCompiler(), g, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, stats := driver.PlanJSONWithStats(rg, p)
		if len(stats.EntryErrors) != 0 || len(stats.ToolchainErrors) != 0 {
			t.Fatalf("%+v", stats)
		}
		var parsed struct {
			Artifacts []struct{ Native []driver.NativeInput }
		}
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			t.Fatal(err)
		}
		if len(parsed.Artifacts) != 1 || len(parsed.Artifacts[0].Native) != 2 {
			t.Fatalf("%s", raw)
		}
		encoded, _ := json.Marshal(parsed.Artifacts[0].Native)
		return string(encoded)
	}
	linux := plan("x86_64-linux")
	mac := plan("x86_64-macos")
	if strings.Contains(linux, "Cocoa") || strings.Contains(mac, "sample") || !strings.Contains(mac, "Cocoa") {
		t.Fatalf("linux=%s mac=%s", linux, mac)
	}
	manifest = strings.ReplaceAll(manifest, "FEATURE=1", "FEATURE=2")
	if plan("x86_64-linux") == linux {
		t.Fatal("flags did not change plan")
	}
	before := plan("x86_64-linux")
	nativeScopeFile(t, root, "sdk/value.h", "#define VALUE 9\n")
	if plan("x86_64-linux") == before {
		t.Fatal("include content did not change plan")
	}
	before = plan("x86_64-linux")
	nativeScopeFile(t, root, "lib/libsample.a", "new library identity")
	if plan("x86_64-linux") == before {
		t.Fatal("library content did not change plan")
	}
}

func TestNativeDeclarationsReleasePlanRejectsMissingLibrary(t *testing.T) {
	root := t.TempDir()
	nativeScopeFile(t, root, "main.kg", "fn main() -> Void! {}\n")
	nativeScopeFile(t, root, "mod.kg", `Module { name: "app" }
Toolchain { kigumi: Kigumi { version: ">=0.1" } }
Link { library: "missing_native_declaration_test", package: ".", when: "linux" }
`)
	nativeScopeFile(t, root, "build.kg", `import build from std/build
fn configure(b: build.Builder) -> Void! { let app = b.executable("app", ".", b.request().target())? }
`)
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Policy: policy.Release()})
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	target, _ := buildconfig.ParseTarget(testCompiler(), "x86_64-linux", "")
	g, err := p.Run(target, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rg, err := driver.ResolveGraph(testCompiler(), g, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, stats := driver.PlanJSONWithStats(rg, p)
	if len(stats.EntryErrors) != 1 || !strings.Contains(stats.EntryErrors[0], "release-native-link-identity") {
		t.Fatalf("%+v", stats)
	}
}
