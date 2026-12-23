package sem

import (
	"maps"
	"slices"

	"kigumi/internal/compiler/syntax"
)

// Lang items are compiler-known names that live in std packages. They
// resolve lazily; a missing package is reported once.
var langItemTable = map[string]string{
	"Range":          "std/prelude",
	"Branch":         "std/prelude",
	"Fallback":       "std/prelude",
	"Ordering":       "std/prelude",
	"Eq":             "std/prelude",
	"Hash":           "std/prelude",
	"Ord":            "std/prelude",
	"Plan":           "std/shell",
	"AllocatorScope": "std/alloc",
	"Host":           "std/os",
	"Context":        "std/error",
	"ExitError":      "std/os",
	"FixedArray":     "std/prelude",
	"BoundedArray":   "std/array",
	"joinOwned":      "std/array",
	"Vec":            "std/simd",
	"as":             "std/error",
}

// langItem returns the entity of a lang item, or 0 (and reports
// lang-item-missing at node the first time).
func (r *Result) langItem(f FileID, node syntax.NodeID, name string) EntityID {
	if id, ok := r.langItems[name]; ok {
		return id
	}
	pkgPath, known := langItemTable[name]
	if known {
		if pkg, ok := r.pathIndex[pkgPath]; ok {
			b := r.Scopes[r.Packages[pkg].Scope].Names[name]
			// A function binds as an overload set; a lang item names one alone.
			if b.Ent == 0 && b.Set != 0 && len(r.Overloads[b.Set].Members) == 1 {
				b.Ent = r.Overloads[b.Set].Members[0]
			}
			if b.Ent != 0 {
				r.langItems[name] = b.Ent
				return b.Ent
			}
		}
	}
	r.noteLangItemMissing(f, node, name, name, pkgPath)
	return 0
}

// langItemMissingAt reports a prelude member the compiler relies on, such as the array type's
// `filled`, as a missing lang item.
func (r *Result) langItemMissingAt(f FileID, node syntax.NodeID, member string) {
	name := arrayTypeKey + "." + member
	r.noteLangItemMissing(f, node, name, syntax.ArrayTypeName+"."+member, "std/prelude")
}

type langItemSite struct {
	file       FileID
	node       syntax.NodeID
	item, path string
}

// noteLangItemMissing keeps the earliest site per item and reports it in emit, so the answer does not depend on body order.
func (r *Result) noteLangItemMissing(f FileID, node syntax.NodeID, key, item, path string) {
	r.langItemMissing[key] = true
	if f == 0 {
		return
	}
	here := langItemSite{f, node, item, path}
	if old, ok := r.langItemSites[key]; ok && !r.siteBefore(f, node, old.file, old.node) {
		return
	}
	if r.langItemSites == nil {
		r.langItemSites = map[string]langItemSite{}
	}
	r.langItemSites[key] = here
}

func (r *Result) reportLangItemsMissing() {
	for _, key := range slices.Sorted(maps.Keys(r.langItemSites)) {
		s := r.langItemSites[key]
		r.errAt(s.file, s.node, cLangItemMissing, s.item, s.path)
	}
}
