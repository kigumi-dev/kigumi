package module

import (
	"os"
	"path/filepath"
)

// IsModuleRoot reports whether dir is a module: it holds a mod.kg manifest.
// A module inside another one is loaded on its own; a cmd/ child directory
// never makes its parent a module.
func IsModuleRoot(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ManifestName))
	return err == nil
}

// FindModuleRoot walks up from the absolute dir to the nearest module root;
// ok is false when none is found before the file system root. Callers resolve
// relative paths against CompilerOptions.Cwd before calling.
func FindModuleRoot(dir string) (string, bool) {
	return FindManifestRoot(dir)
}

// FindManifestRoot walks up from the absolute dir to the nearest directory
// holding mod.kg.
func FindManifestRoot(dir string) (string, bool) {
	return findRoot(dir, IsModuleRoot)
}

func findRoot(dir string, match func(string) bool) (string, bool) {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if match(d) {
			return d, true
		}
		if filepath.Dir(d) == d {
			return "", false
		}
	}
}
