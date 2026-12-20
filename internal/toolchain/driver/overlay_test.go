package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func TestOverlayWithRelativeModuleRoot(t *testing.T) {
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
	write("mod.kg", "Module {\n    name: \"ov\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	write("main.kg", "print \"disk\"\n")
	std, _ := filepath.Abs("../../../std")
	chdir(t, root)
	overlay := map[string][]byte{
		filepath.Join(root, "main.kg"): []byte("print \"overlay\"\n"),
	}
	m, err := driver.LoadModule(".", driver.LoadOptions{Compiler: testCompilerAt(root), StdRoot: std, Overlay: overlay})
	if err != nil {
		t.Fatal(err)
	}
	p := m.Packages["ov"]
	if p == nil || len(p.Files) != 1 {
		t.Fatalf("root package = %+v", p)
	}
	if src := string(p.Files[0].File.Src); !strings.Contains(src, "overlay") {
		t.Fatalf("relative root ignored the absolute overlay key: source %q", src)
	}
}

func TestOverlayOnlyScriptEntry(t *testing.T) {
	root := t.TempDir()
	std, _ := filepath.Abs("../../../std")
	chdir(t, root)
	overlay := map[string][]byte{
		filepath.Join(root, "main.kg"): []byte("print \"overlay-only\"\n"),
	}
	m, err := driver.LoadModule(".", driver.LoadOptions{
		Compiler:   testCompilerAt(root),
		StdRoot:    std,
		Entry:      "main.kg",
		ScriptOnly: true,
		Overlay:    overlay,
	})
	if err != nil {
		t.Fatal(err)
	}
	p := m.Packages["main"]
	if p == nil || len(p.Files) != 1 || !strings.Contains(string(p.Files[0].File.Src), "overlay-only") {
		t.Fatalf("overlay-only script was not indexed: %+v", p)
	}
}

func TestBuildFileOverlayWithRelativeRoot(t *testing.T) {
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
	write("mod.kg", "Module {\n    name: \"ovbf\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	write("main.kg", "print \"ok\"\n")
	std, _ := filepath.Abs("../../../std")
	program := "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let a = b.executable(\"app\", \"\", b.request().target())?\n}\n"
	overlay := map[string][]byte{filepath.Join(root, driver.BuildFileName): []byte(program)}
	chdir(t, root)
	opts := driver.LoadOptions{Compiler: testCompilerAt(root), StdRoot: std, Overlay: overlay}
	bf, ok, err := driver.CheckBuildFile(".", opts)
	if err != nil || !ok {
		t.Fatalf("CheckBuildFile overlay-only: ok=%v err=%v", ok, err)
	}
	if bf.HasErrors() {
		t.Fatalf("overlay build.kg has errors:\n%s", bf.Render())
	}
	m, err := driver.LoadModule(".", driver.LoadOptions{Compiler: opts.Compiler, StdRoot: std, Overlay: overlay})
	if err != nil {
		t.Fatal(err)
	}
	if tree, ok, err := driver.CheckBuildFileIn(m, overlay); err != nil || !ok || tree.HasErrors() {
		t.Fatalf("CheckBuildFileIn overlay-only: ok=%v err=%v errors=%v", ok, err, tree != nil && tree.HasErrors())
	}
}
