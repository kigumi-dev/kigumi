package module

import buildconfig "kigumi/internal/toolchain/config"

// LockDependencyUses reports whether a selected, kept dependency manifest
// still names a Require that a caller is about to remove. The lock itself does
// not encode dependency edges, so this reads the cached manifests without
// fetching.
func LockDependencyUses(o buildconfig.CompilerOptions, local Local, lock Lock, unused map[string]bool) bool {
	for key, entry := range lock.Entries {
		if unused[key] {
			continue
		}
		dir, missing, err := DepDir(o, local, entry.Require(), true)
		if err != nil || missing {
			continue
		}
		mf, ok, err := ReadModFile(dir)
		if err != nil || !ok {
			continue
		}
		for _, sub := range mf.Requires {
			if unused[sub.Key()] {
				return true
			}
		}
	}
	return false
}
