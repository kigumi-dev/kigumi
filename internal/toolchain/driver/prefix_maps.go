package driver

import (
	"sort"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

// reproduciblePrefixMaps names the directories a C input can come from, so the
// paths a reproducible build embeds do not depend on the cwd, the module's
// location, a local replacement's location or the dependency cache's location.
// The maps go widest first; the C compiler takes the last match, so the
// narrowest directory must end the list.
func reproduciblePrefixMaps(m *Module, buildDir string) []buildconfig.PrefixMap {
	abs := func(dir string) string {
		if a, err := m.compiler.Abs(dir); err == nil {
			return a
		}
		return dir
	}
	maps := []buildconfig.PrefixMap{{Dir: abs(m.Root), Prefix: "."}}
	names := make([]string, 0, len(m.local.Replaces))
	for name := range m.local.Replaces {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		maps = append(maps, buildconfig.PrefixMap{Dir: abs(m.local.Replaces[name]), Prefix: "/kigumi/local/" + name})
	}
	if mods, err := module.CacheModulesDir(m.compiler); err == nil {
		maps = append(maps, buildconfig.PrefixMap{Dir: abs(mods), Prefix: "/kigumi/mod"})
	}
	return append(maps, buildconfig.PrefixMap{Dir: abs(buildDir), Prefix: "."})
}
