package sem

import "kigumi/internal/compiler/syntax"

func (r *Result) checkVariantPreludeCollision(f FileID, v syntax.NodeID, name string) {
	if k := r.Entities[r.lookupUniverse(name)].Kind; needsVariantRename(k) {
		r.errAt(f, v, cVariantPreludeCollision, name, "predeclared", collisionNoun(k), name)
		return
	}
	if b, ok := r.Scopes[r.prelude].Names[name]; ok && r.reportScopeCollision(f, v, name, b, "prelude") {
		return
	}
	if b, ok := r.Scopes[r.fileScopes[f]].Names[name]; ok && r.reportScopeCollision(f, v, name, b, "imported") {
		return
	}
	if b, ok := r.Scopes[r.Packages[r.packageOf(f)].Scope].Names[name]; ok {
		r.reportScopeCollision(f, v, name, b, "declared")
	}
}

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
		if k := r.Entities[target].Kind; needsVariantRename(k) {
			r.errAt(f, v, cVariantPreludeCollision, name, what, collisionNoun(k), name)
			return true
		}
	}
	return false
}

func needsVariantRename(k EntityKind) bool {
	return isCollisionEntity(k) && !isTypeLikeEntity(k) && k != EntVariant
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
