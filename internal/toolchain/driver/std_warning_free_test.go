package driver_test

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

// TestStdLoadsWithoutWarnings wants every std package to check with no diagnostic of its own and the lazy std check to stand without a retry: a std warning makes the lazy check redo every body, which doubles the start of each program.
func TestStdLoadsWithoutWarnings(t *testing.T) {
	std := stdRoot(t)
	pkgs := []string{""}
	err := filepath.WalkDir(std, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == std {
			return err
		}
		if kg, _ := filepath.Glob(filepath.Join(path, "*.kg")); len(kg) > 0 {
			rel, _ := filepath.Rel(std, path)
			pkgs = append(pkgs, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range pkgs {
		name := pkg
		if name == "" {
			name = "no_import"
		}
		t.Run(strings.ReplaceAll(name, "/", "_"), func(t *testing.T) {
			t.Parallel()
			src := "print \"hi\"\n"
			if pkg != "" {
				src = "import used from std/" + pkg + "\n" + src
			}
			root := t.TempDir()
			writeSweep(t, root, map[string]string{"main/main.kg": src})
			for _, lazy := range []bool{true, false} {
				opts := driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Entry: "main/main.kg", UnitCheck: lazy, LazyStd: lazy}
				m, err := driver.LoadModule(root, opts)
				if err != nil {
					t.Fatal(err)
				}
				res, err := driver.Check(m)
				if err != nil {
					t.Fatal(err)
				}
				for _, line := range strings.Split(res.Render(), "\n") {
					if strings.Contains(line, "--> std/") {
						t.Errorf("lazy=%v: std reports a diagnostic: %s", lazy, line)
					}
				}
				if lazy && m.UnitStats().LazyRetries != 0 {
					t.Errorf("the lazy std check retried %d times", m.UnitStats().LazyRetries)
				}
			}
		})
	}
}
