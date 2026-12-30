package driver_test

import (
	"bytes"
	"kigumi/internal/devkit/hosttool"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/buildgraph"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func loadMobileModule(t *testing.T, target buildconfig.Target, src string) *driver.Module {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"mobile\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMobileEmitIsEntrylessLibraryIR(t *testing.T) {
	t.Parallel()
	target := mustTarget(t, "aarch64-linux-android26", "")
	m := loadMobileModule(t, target, `
fn helper(n: Int) -> Int { n + 1 }

export(C) {
    pub fn mobile_ping() -> Int { helper(6) }
}
`)
	var stderr bytes.Buffer
	ir, ok, err := driver.Compile(m, &stderr)
	if err != nil || !ok {
		t.Fatalf("compile: %v ok=%v\n%s", err, ok, stderr.String())
	}
	for _, bad := range []string{"define i32 @main("} {
		if strings.Contains(ir, bad) {
			t.Errorf("mobile library IR must not contain %q:\n%s", bad, ir)
		}
	}
	for _, want := range []string{"define i32 @kigumi_main(", "define internal void @kg_init_once(", "define i64 @mobile_ping(", "define hidden i64 @"} {
		if !strings.Contains(ir, want) {
			t.Errorf("mobile library IR lacks %q:\n%s", want, ir)
		}
	}
}

func TestMobileEmitWithEntryUsesKigumiMain(t *testing.T) {
	t.Parallel()
	target := mustTarget(t, "aarch64-ios-simulator", "")
	m := loadMobileModule(t, target, `
export(C) {
    pub fn mobile_ping() -> Int { 7 }
}

print "init"
`)
	var stderr bytes.Buffer
	ir, ok, err := driver.Compile(m, &stderr)
	if err != nil || !ok {
		t.Fatalf("compile: %v ok=%v\n%s", err, ok, stderr.String())
	}
	if strings.Contains(ir, "define i32 @main(") {
		t.Errorf("mobile library IR must not define C main:\n%s", ir)
	}
	if !strings.Contains(ir, "define i32 @kigumi_main(") {
		t.Errorf("mobile library IR must define kigumi_main:\n%s", ir)
	}
	body := ""
	if start := strings.Index(ir, "define i32 @kigumi_main("); start >= 0 {
		body = ir[start:]
	}
	if !strings.Contains(body, "@kg_init_once(i32 %argc, ptr %argv)") {
		t.Errorf("kigumi_main must initialize the runtime through kg_init_once:\n%s", body)
	}
	if strings.Contains(body, "@kg_fini_statics()") {
		t.Errorf("library kigumi_main must not finalize statics:\n%s", body)
	}
}

func TestMobileLibraryGraphRules(t *testing.T) {
	t.Parallel()
	compiler := testCompiler()
	lib := &buildgraph.Artifact{ID: 0, Name: "lib", Kind: "library", Target: buildgraph.Target{Triple: "aarch64-linux-android26"}}
	if _, err := driver.ResolveGraph(compiler, &buildgraph.Graph{Artifacts: []*buildgraph.Artifact{lib}}, nil); err != nil {
		t.Fatalf("mobile library artifact must resolve: %v", err)
	}
	exe := &buildgraph.Artifact{ID: 0, Name: "app", Kind: "executable", Target: buildgraph.Target{Triple: "aarch64-linux-android26"}}
	if _, err := driver.ResolveGraph(compiler, &buildgraph.Graph{Artifacts: []*buildgraph.Artifact{exe}}, nil); err == nil || !strings.Contains(err.Error(), "use Builder.library") {
		t.Fatalf("mobile executable artifact should be rejected: %v", err)
	}
	script := 0
	withLink := &buildgraph.Artifact{ID: 0, Name: "lib", Kind: "library", Target: buildgraph.Target{Triple: "aarch64-linux-android26"}, LinkerScript: &script}
	if _, err := driver.ResolveGraph(compiler, &buildgraph.Graph{Artifacts: []*buildgraph.Artifact{withLink}, Files: []buildgraph.FileRef{{ID: 0, Kind: "literal", Path: "x.ld"}}}, nil); err == nil {
		t.Fatal("mobile library artifact with a linker script should be rejected")
	}
}

// TestMobileArchiveBuildWithSysroot exercises the real hosted archive build
// when KIGUMI_TEST_MOBILE_TARGET and KIGUMI_SYSROOT name a real SDK; otherwise it skips.
func TestMobileArchiveBuildWithSysroot(t *testing.T) {
	triple := os.Getenv("KIGUMI_TEST_MOBILE_TARGET")
	sysroot := os.Getenv("KIGUMI_SYSROOT")
	if triple == "" || sysroot == "" {
		t.Skip("set KIGUMI_TEST_MOBILE_TARGET and KIGUMI_SYSROOT to run the mobile archive build")
	}
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	target := mustTarget(t, triple, "")
	compiler := testCompiler()
	compiler.Sysroot = sysroot
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"mobilebuild\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte("export(C) {\n    pub fn kg_test_add(a: i32, b: i32) -> i32 { a + b }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: compiler, StdRoot: std, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "libmobile.a")
	var stderr bytes.Buffer
	report := driver.BuildReport{}
	ok, err := driver.BuildWith(m, out, &stderr, driver.BuildOptions{Target: target, Report: &report})
	if err != nil || !ok {
		t.Fatalf("mobile archive build failed: err=%v ok=%v\n%s", err, ok, stderr.String())
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("!<arch>\n")) {
		t.Fatalf("output is not a static archive: %q", data[:min(len(data), 8)])
	}
	if !report.Archive {
		t.Error("BuildReport.Archive must be true for a mobile archive")
	}
	if report.Linkage.String() != "" {
		t.Errorf("mobile archive must report no linkage: %q", report.Linkage.String())
	}
	if nm, err := exec.LookPath("nm"); err == nil {
		out, err := exec.Command(nm, out).CombinedOutput()
		if err == nil {
			text := string(out)
			if !strings.Contains(text, "kigumi_main") || !strings.Contains(text, "kg_test_add") {
				t.Errorf("archive symbols lack kigumi_main/kg_test_add:\n%s", text)
			}
			if strings.Contains(text, " T main\n") || strings.Contains(text, " T _main\n") {
				t.Errorf("archive must not define a process main:\n%s", text)
			}
		}
	}
}

func TestMobileHeaderImportUsesSysroot(t *testing.T) {
	if _, ok := hosttool.ManagedZig(testCompiler().Home); !ok {
		t.Skip("no zig")
	}
	for _, triple := range []string{"aarch64-linux-android26", "aarch64-ios-simulator"} {
		t.Run(triple, func(t *testing.T) {
			t.Parallel()
			sdk := t.TempDir()
			if err := os.MkdirAll(filepath.Join(sdk, "usr", "include"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(sdk, "usr", "include", "sdk_value.h"), []byte("int sdk_fn(int);\n#define SDK_VALUE 11\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"mobilehdr\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nHeader {\n    path: \"wrapper.h\"\n    package: \"probe\"\n}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "wrapper.h"), []byte("#include <sdk_value.h>\nint wrapper(int);\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte("print 1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			compiler := testCompiler()
			compiler.Sysroot = sdk
			compiler.CacheDir = t.TempDir()
			std, _ := filepath.Abs("../../../std")
			target := mustTarget(t, triple, "")
			if _, err := driver.LoadModule(root, driver.LoadOptions{Compiler: compiler, StdRoot: std, Target: target}); err != nil {
				t.Fatalf("mobile Header import failed: %v", err)
			}
		})
	}
}
