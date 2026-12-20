package driver_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

// TestSourceCandidates expands Source directories and keeps only the
// candidates whose platform suffix matches the target.
func TestSourceCandidates(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"native\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nSource { c: \"native\" }\nSource { asm: \"boot\" }\nSource { c: \"one.c\" }\nSource { c: \"only_arm64.c\" }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte("print \"x\"\n"), 0o644)
	os.WriteFile(filepath.Join(root, "one.c"), nil, 0o644)
	os.WriteFile(filepath.Join(root, "only_arm64.c"), nil, 0o644)
	os.MkdirAll(filepath.Join(root, "native"), 0o755)
	os.MkdirAll(filepath.Join(root, "boot"), 0o755)
	for _, f := range []string{"native/x.c", "native/x_linux.c", "native/x_windows.c", "native/x_freestanding.c", "native/notes.txt", "boot/start_amd64.s", "boot/start_arm64.s", "boot/common.S", "boot/x.c"} {
		os.WriteFile(filepath.Join(root, f), nil, 0o644)
	}
	target, _ := buildconfig.ParseTarget(testCompiler(), "x86_64-linux", "")
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range m.Sources {
		rel, _ := filepath.Rel(root, s)
		got = append(got, filepath.ToSlash(rel))
	}
	slices.Sort(got)
	want := []string{"boot/common.S", "boot/start_amd64.s", "native/x.c", "native/x_linux.c", "one.c"}
	if !slices.Equal(got, want) {
		t.Fatalf("sources for x86_64-linux: %s", strings.Join(got, " "))
	}
}

// A Source directory names the files its extension rule leaves out; the selection itself stays the same.
func TestSourceDirectoryWarnsAboutSkippedFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"native\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nSource { c: \"native\" }\nSource { asm: \"boot\" }\nSource { c: \"clean\" }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte("print \"x\"\n"), 0o644)
	for _, f := range []string{"native/a.c", "native/a.h", "native/a.hpp", "native/a.inc", "native/b.cpp", "native/boot.s", "native/NOTES", "native/Makefile", "native/.DS_Store", "native/.hidden", "boot/start.S", "boot/x.c", "clean/ok.c", "clean/ok.h"} {
		os.MkdirAll(filepath.Join(root, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(root, f), nil, 0o644)
	}
	target, _ := buildconfig.ParseTarget(testCompiler(), "x86_64-linux", "")
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sources) != 3 {
		t.Errorf("selection changed: %v", m.Sources)
	}
	var got []string
	for _, v := range m.LoadWarnings() {
		if v.ID != "source-files-skipped" {
			t.Errorf("unexpected warning %s", v.ID)
		}
		got = append(got, v.Subject)
	}
	want := []string{
		`Source { c: "native" } in native builds only .c files and skips b.cpp, boot.s (extensions .cpp, .s); name them directly, or use the Source kind that matches them`,
		`Source { asm: "boot" } in native builds only .s / .S files and skips x.c (extensions .c); name them directly, or use the Source kind that matches them`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
