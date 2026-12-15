package cheader

import "kigumi/internal/lang/universe"

// A name the checker rejects at top level is renamed like a keyword.
var kigumiPredeclared = func() map[string]bool {
	set := map[string]bool{}
	for _, n := range universe.Names() {
		set[n] = true
	}
	return set
}()

func reservedName(name string) bool { return kigumiKeywords[name] || kigumiPredeclared[name] }
