package sem

import "kigumi/internal/compiler/syntax"

func (r *Result) checkVariantPreludeCollision(f FileID, v syntax.NodeID, name string) {
	if k := r.Entities[r.lookupUniverse(name)].Kind; isCollisionEntity(k) {
		r.errAt(f, v, cVariantPreludeCollision, name, "predeclared", collisionNoun(k), name)
		return
	}
	if b, ok := r.Scopes[r.prelude].Names[name]; ok && r.reportScopeCollision(f, v, name, b, "prelude") {
		return
	}
	if b, ok := r.Scopes[r.fileScopes[f]].Names[name]; ok && r.reportScopeCollision(f, v, name, b, "imported") {
		return
	}
	// Variants are never bound in the package scope (declareVariants only
	// records them in r.variantNames), so this can't fire on a sibling
	// ADT's variant; that ambiguity is variantNames' concern, not this one's.
	if b, ok := r.Scopes[r.Packages[r.packageOf(f)].Scope].Names[name]; ok {
		r.reportScopeCollision(f, v, name, b, "declared")
	}
}

// Set is checked first because a fn binds an overload set there (Ent == 0);
// an import's Target is already flattened to a concrete entity.
func (r *Result) reportScopeCollision(f FileID, v syntax.NodeID, name string, b Binding, what string) bool {
	if b.Set != 0 {
		r.errAt(f, v, cVariantPreludeCollision, name, what, collisionNoun(EntFn), name)
		return true
	}
	target := r.resolveAlias(b.Ent)
	if r.Entities[target].Kind == EntImport {
		target = r.Entities[target].Target
	}
	if !r.poisoned(target) {
		if k := r.Entities[target].Kind; isCollisionEntity(k) {
			r.errAt(f, v, cVariantPreludeCollision, name, what, collisionNoun(k), name)
			return true
		}
	}
	return false
}

func isTypeLikeEntity(k EntityKind) bool {
	return k == EntType || k == EntAlias || k == EntInterface
}

func isCollisionEntity(k EntityKind) bool {
	switch k {
	case EntType, EntAlias, EntInterface, EntConstraint, EntVariant, EntFn, EntConst, EntStatic, EntContextKey, EntIntrinsic, EntPackage:
		return true
	}
	return false
}

func collisionNoun(k EntityKind) string {
	if isTypeLikeEntity(k) {
		return "type"
	}
	return k.String()
}
