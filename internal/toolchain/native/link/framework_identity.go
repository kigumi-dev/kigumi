package link

import (
	"path/filepath"

	buildconfig "kigumi/internal/toolchain/config"
)

func resolveFrameworkIdentity(lib Library, t buildconfig.Target) (LinkIdentity, bool) {
	id := LinkIdentity{Library: lib.Framework}
	if t.OS != "darwin" && t.OS != "ios" {
		return id, false
	}
	dirs := append([]string{}, lib.FrameworkPaths...)
	if lib.Sysroot != "" {
		dirs = append(dirs, filepath.Join(lib.Sysroot, "System/Library/Frameworks"))
	}
	for _, dir := range dirs {
		for _, name := range []string{lib.Framework, lib.Framework + ".tbd"} {
			path := filepath.Join(dir, lib.Framework+".framework", name)
			if digest, err := digestFile(path); err == nil {
				id.ResolvedPath, id.Digest = path, digest
				return id, true
			}
		}
	}
	return id, false
}
