package sem

import "kigumi/internal/compiler/syntax"

func (r *Result) resolveTypePath(f FileID, scope ScopeID, n syntax.NodeID, pos typePos) TypeID {
	t := r.tree(f)
	tp := t.View(n).AsTypePath()
	path := tp.Path().ID()
	if r.legacyArrayType(f, scope, n) {
		return TyPoison
	}
	ent := r.resolveTypeName(f, scope, path)
	if ent == 0 {
		return TyPoison
	}
	r.Files[f].Uses[path] = ent
	r.Files[f].Uses[n] = ent
	var args []TypeID
	before := r.borrowArgs.borrowErrs
	if tp.Args().Valid() {
		params := r.genericParamsOf(ent)
		argPos := posTypeArg
		if r.Types.BorrowWrapper(ent) {
			argPos = pos.wrap()
		}
		for i, a := range tp.Args().EnumerateIDs() {
			args = append(args, r.resolveGenericArg(f, scope, a, entAt(params, i), argPos))
		}
	}
	r.noteWrittenArgs(f, n, ent, args, before)
	r.checkLifetimeEscapeArgs(f, n, ent, args)
	r.checkTaskEscapeArgs(f, n, ent, args)
	return r.instantiateTypeEntity(f, n, ent, args, pos)
}

func (r *Result) genericParamsOf(ent EntityID) []EntityID {
	switch r.Entities[ent].Kind {
	case EntType:
		return r.typeDecl(ent).Params
	case EntAlias:
		return r.aliasParams[ent]
	case EntInterface:
		return r.iface(ent).Params
	}
	return nil
}

// param is 0 when unknown, e.g. an arity mismatch.
func (r *Result) resolveGenericArg(f FileID, scope ScopeID, n syntax.NodeID, param EntityID, pos typePos) TypeID {
	if param != 0 {
		info := r.typeParam(param)
		switch {
		case info.IsConst:
			return r.resolveConstArg(f, scope, n, info.ConstType)
		case info.IsLifetime:
			return r.resolveLifetimeArg(f, scope, n, param)
		}
	}
	return r.resolveType(f, scope, n, pos)
}

func (r *Result) instantiateTypeEntity(f FileID, n syntax.NodeID, ent EntityID, args []TypeID, pos typePos) TypeID {
	e := &r.Entities[ent]
	switch e.Kind {
	case EntAlias:
		params := r.aliasParams[ent]
		if !r.checkArity(f, n, ent, len(params), len(args)) {
			return TyPoison
		}
		target := r.aliasType(ent)
		if len(params) == 0 {
			return target
		}
		subst := map[EntityID]TypeID{}
		for i, p := range params {
			subst[p] = args[i]
		}
		return r.Types.Subst(target, subst)
	case EntTypeParam:
		if len(args) > 0 {
			r.errAt(f, n, cTypeNotGeneric, e.Name)
		}
		return r.Types.Param(ent)
	case EntConstraint:
		r.errAt(f, n, cConstraintAsType, e.Name)
		return TyPoison
	case EntInterface:
		if !r.checkArity(f, n, ent, len(r.iface(ent).Params), len(args)) {
			return TyPoison
		}
		if pos != posConstraint && !r.objectSafe(ent) {
			r.errAt(f, n, cIfaceNotObjectSafe, e.Name, r.iface(ent).ObjectSafeWhy)
		}
		return r.Types.Iface(ent, args)
	case EntType:
		info := r.typeDecl(ent)
		if e.Type != 0 && len(info.Params) == 0 {
			if len(args) > 0 {
				r.errAt(f, n, cTypeNotGeneric, e.Name)
			}
			return e.Type
		}
		if !r.checkArity(f, n, ent, len(info.Params), len(args)) {
			return TyPoison
		}
		return r.Types.Named(ent, args)
	}
	r.errAt(f, n, cNotAType, e.Name, "a "+e.Kind.String())
	return TyPoison
}

func (r *Result) checkArity(f FileID, n syntax.NodeID, ent EntityID, want, got int) bool {
	switch {
	case want == got:
		return true
	case got == 0:
		r.errAt(f, n, cTypeArgsMissing, r.Entities[ent].Name, r.Entities[ent].Name)
	case want == 0:
		r.errAt(f, n, cTypeNotGeneric, r.Entities[ent].Name)
	default:
		r.errAt(f, n, cTypeArgCount, r.Entities[ent].Name, want, plural(want), got)
	}
	return false
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
