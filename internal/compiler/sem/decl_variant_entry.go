package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

func (r *Result) checkVariantEntryCollision(f FileID, v syntax.NodeID, name string) bool {
	pkg := r.packageOf(f)
	if r.Packages[pkg].Entry != 0 && slices.Contains(r.entryOnlyNames(), name) {
		r.errAt(f, v, cEntryNameRedeclared, name)
		return true
	}
	return false
}
