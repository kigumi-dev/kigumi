package module

import (
	"os"
	"path/filepath"
)

// IsModuleRoot reports whether dir is a module: it holds a mod.kg manifest
// or a cmd/ directory. A module inside another one is loaded on its own.
func IsModuleRoot(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ManifestName)); err == nil {
		return true
	}
	st, err := os.Stat(filepath.Join(dir, "cmd"))
	return err == nil && st.IsDir()
}

// FindModuleRoot walks up from dir to the nearest module root; ok is false
// when none is found before the file system root.
func FindModuleRoot(dir string) (string, bool) {
	return findRoot(dir, IsModuleRoot)
}

// FindManifestRoot walks up from dir to the nearest directory holding mod.kg.
func FindManifestRoot(dir string) (string, bool) {
	return findRoot(dir, func(d string) bool {
		_, err := os.Stat(filepath.Join(d, ManifestName))
		return err == nil
	})
}

func findRoot(dir string, match func(string) bool) (string, bool) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if match(d) {
			return d, true
		}
		if filepath.Dir(d) == d {
			return "", false
		}
	}
}
