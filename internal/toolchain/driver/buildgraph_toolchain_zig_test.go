package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/zig/store"
)

func writeZigToolchainModule(t *testing.T, zigPin string) string {
	t.Helper()
	root := t.TempDir()
	manifest := "Module {\n    name: \"tc-zig\"\n}\nToolchain {\n    kigumi: Kigumi { version: \">=0.1\" }\n"
	if zigPin != "" {
		manifest += "    zig: Zig { version: \"" + zigPin + "\" }\n"
	}
	manifest += "}\n"
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	program := "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n" +
		"    let cc = b.toolchain()\n" +
		"    let _ = b.runTool(cc, \"cc\", Array.of(\"--version\"), Array.empty[build.FilePath](), Array.empty[String](), Array.empty[build.Secret]())?\n" +
		"}\n"
	if err := os.WriteFile(filepath.Join(root, "build.kg"), []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func writeFakeZig(t *testing.T, path, version string) {
	t.Helper()
	script := "#!/bin/sh\nif [ \"$1\" = version ]; then echo '" + version + "'; exit 0; fi\nexit 1\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func buildProgramCompiler(t *testing.T, root string, zigPath, zigHome string) (buildconfig.CompilerOptions, *driver.FrameworkDescriptor) {
	t.Helper()
	o := testCompilerAt(root)
	o.PathDirs = nil
	o.CCompilerArgv = nil
	o.Home = t.TempDir()
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{
		Compiler: o, StdRoot: std, Offline: true, ZigPath: zigPath, ZigHome: zigHome,
	})
	if err != nil || !ok {
		t.Fatalf("load build program: ok=%v err=%v", ok, err)
	}
	out := t.TempDir()
	g, err := p.Run(buildconfig.HostTarget(), nil, out)
	if err != nil {
		t.Fatal(err)
	}
	cc, err := driver.CCompilerFor(p.Module)
	if err != nil {
		t.Fatal(err)
	}
	o.CCompilerArgv = cc
	rg, err := driver.ResolveGraph(o, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rg.Frameworks) != 1 {
		t.Fatalf("got %d frameworks, want built-in toolchain", len(rg.Frameworks))
	}
	return o, &rg.Frameworks[0]
}

// TestToolchainFrameworkUsesExplicitZig covers LL-1: KIGUMI_ZIG is used when
// PATH cannot find zig, and registers both cc and ld.
func TestToolchainFrameworkUsesExplicitZig(t *testing.T) {
	t.Parallel()
	zig := fakeZigReporting(t, "0.17.0")
	root := writeZigToolchainModule(t, "")
	_, fd := buildProgramCompiler(t, root, zig, t.TempDir())
	cc, ok := fd.Tools["cc"]
	if !ok || cc.Path != zig || len(cc.Args) == 0 || cc.Args[0] != "cc" {
		t.Fatalf("cc = %+v, %v; want %s cc", cc, ok, zig)
	}
	ld, ok := fd.Tools["ld"]
	if !ok || ld.Path != zig || len(ld.Args) == 0 || ld.Args[0] != "ld.lld" {
		t.Fatalf("ld = %+v, %v; want %s ld.lld", ld, ok, zig)
	}
}

// TestToolchainFrameworkUsesPinnedStoreZig covers LL-1: a manifest pin
// resolves the managed store without PATH or KIGUMI_ZIG.
func TestToolchainFrameworkUsesPinnedStoreZig(t *testing.T) {
	t.Parallel()
	o := testCompilerAt(t.TempDir())
	o.Home = t.TempDir()
	storeRoot, err := o.ZigStoreRoot("")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Stage(storeRoot, "0.17.0")
	if err != nil {
		t.Fatal(err)
	}
	writeFakeZig(t, store.BinaryPath(st.Dir), "0.17.0")
	if err := store.WriteManifest(st.Dir, store.Manifest{Version: "0.17.0", OS: "linux", Arch: "x86_64", InstalledAt: time.Now(), Obtained: "release"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Commit(); err != nil {
		t.Fatal(err)
	}
	root := writeZigToolchainModule(t, "0.17.0")
	_, fd := buildProgramCompiler(t, root, "", storeRoot)
	if cc, ok := fd.Tools["cc"]; !ok || cc.Path != store.BinaryPath(store.VersionDir(storeRoot, "0.17.0")) {
		t.Fatalf("cc = %+v, %v; want managed store 0.17.0", cc, ok)
	}
}

// TestToolchainFrameworkRejectsBrokenExplicitZig covers LL-1: a missing
// KIGUMI_ZIG is reported as a Zig resolution error, not an unregistered tool.
func TestToolchainFrameworkRejectsBrokenExplicitZig(t *testing.T) {
	t.Parallel()
	root := writeZigToolchainModule(t, "")
	missing := filepath.Join(t.TempDir(), "missing-zig")
	o := testCompilerAt(root)
	o.PathDirs = nil
	o.Home = t.TempDir()
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{
		Compiler: o, StdRoot: std, Offline: true, ZigPath: missing, ZigHome: t.TempDir(),
	})
	if err != nil || !ok {
		t.Fatalf("load build program: ok=%v err=%v", ok, err)
	}
	if _, err := driver.CCompilerFor(p.Module); err == nil {
		t.Fatal("broken KIGUMI_ZIG was accepted")
	} else if !strings.Contains(err.Error(), "KIGUMI_ZIG") || !strings.Contains(err.Error(), missing) {
		t.Fatalf("broken KIGUMI_ZIG error must name the override and path, got %v", err)
	}
}

func TestToolchainFrameworkReportsMissingCompiler(t *testing.T) {
	t.Parallel()
	root := writeZigToolchainModule(t, "")
	o := testCompilerAt(root)
	o.PathDirs = nil
	o.CCompilerArgv = nil
	o.Home = t.TempDir()
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{
		Compiler: o, StdRoot: std, Offline: true, ZigHome: t.TempDir(),
	})
	if err != nil || !ok {
		t.Fatalf("load build program: ok=%v err=%v", ok, err)
	}
	g, err := p.Run(buildconfig.HostTarget(), nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = driver.ResolveGraph(o, g, nil)
	if err == nil || !strings.Contains(err.Error(), "KIGUMI_ZIG") || strings.Contains(err.Error(), "not registered by framework") {
		t.Fatalf("missing compiler must diagnose configuration, got %v", err)
	}
}
