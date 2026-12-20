package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/module"
)

func TestWorkspaceReservedFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	nativeScopeFile(t, root, "mod.kg", "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	nativeScopeFile(t, root, "main.kg", "print \"hello\"\n")
	nativeScopeFile(t, root, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \".\" }\n")
	m := nativeScopeLoad(t, root, driver.LoadOptions{})
	for _, p := range m.Packages {
		for _, tree := range p.Files {
			if filepath.Base(tree.File.Name) == module.WorkspaceFileName {
				t.Fatal("workspace entered source package")
			}
		}
	}
	if _, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), Entry: "workspace.kg"}); err == nil || !strings.Contains(err.Error(), "configuration file") {
		t.Fatalf("workspace entry: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "workspace.kg"), []byte("fn oldSource() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()}); err == nil || !strings.Contains(err.Error(), "rename ordinary source") {
		t.Fatalf("reserved source was silently excluded: %v", err)
	}
}

func TestWorkspaceFormat(t *testing.T) {
	t.Parallel()
	input := "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"a\" }\n"
	out, err := driver.Format(driver.Source{Path: "workspace.kg", Src: []byte(input)})
	if err != nil || !strings.Contains(out, "Workspace") {
		t.Fatalf("format: %q %v", out, err)
	}
	again, err := driver.Format(driver.Source{Path: "workspace.kg", Src: []byte(out)})
	if err != nil || again != out {
		t.Fatalf("not idempotent: %q %v", again, err)
	}
	for _, input := range []string{"let x = 1\n", "Workspace { format: \"1\", default: \"a\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"a\" }\n"} {
		if _, err := driver.Format(driver.Source{Path: "workspace.kg", Src: []byte(input)}); err == nil {
			t.Fatalf("formatted invalid workspace %q", input)
		}
	}
}
