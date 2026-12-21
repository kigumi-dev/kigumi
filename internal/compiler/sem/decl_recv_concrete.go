package sem

import "kigumi/internal/compiler/syntax"

// receiverBinderText spells one binder the way a receiver names it.
func (r *Result) receiverBinderText(t *syntax.Tree, bn syntax.NodeID) string {
	switch t.Kind(bn) {
	case syntax.TypePath:
		return t.View(bn).AsTypePath().Path().Join(".")
	case syntax.GenericParam:
		return t.View(bn).AsGenericParam().Name().Text()
	}
	return ""
}

// receiverAllGeneric reports whether every binder names the matching owner parameter.
func (r *Result) receiverAllGeneric(t *syntax.Tree, binders []syntax.NodeID, params []EntityID) bool {
	for i, bn := range binders {
		if r.receiverBinderText(t, bn) != r.Entities[params[i]].Name {
			return false
		}
	}
	return true
}

// receiverAnyGeneric reports whether any binder names the matching owner parameter.
func (r *Result) receiverAnyGeneric(t *syntax.Tree, binders []syntax.NodeID, params []EntityID) bool {
	for i, bn := range binders {
		if r.receiverBinderText(t, bn) == r.Entities[params[i]].Name {
			return true
		}
	}
	return false
}

// resolveConcreteReceiver resolves a limited receiver's all-concrete arguments.
func (r *Result) resolveConcreteReceiver(f FileID, scope ScopeID, owner EntityID, name string, recv syntax.NodeID, binders []syntax.NodeID) ([]TypeID, bool) {
	t := r.tree(f)
	args := make([]TypeID, 0, len(binders))
	for _, bn := range binders {
		if t.Kind(bn) == syntax.GenericParam {
			gp := t.View(bn).AsGenericParam()
			if gp.Flags()&(syntax.FlagConst|syntax.FlagLifetime) != 0 || gp.Bound().Valid() {
				r.errAt(f, recv, cRecvBinderMismatch, r.binderText(owner), name)
				return nil, false
			}
			if b, _, ok := r.lookup(scope, gp.Name().Text()); !ok || b.Ent == 0 {
				r.errAt(f, recv, cRecvBinderMismatch, r.binderText(owner), name)
				return nil, false
			}
		}
		typ := r.resolveConcreteReceiverType(f, scope, bn)
		if typ == TyPoison || !r.isConcreteReceiverType(typ) {
			if typ != TyPoison {
				r.errAt(f, recv, cRecvBinderMismatch, r.binderText(owner), name)
			}
			return nil, false
		}
		args = append(args, typ)
	}
	return args, true
}

// resolveConcreteReceiverType resolves one concrete binder, which the parser keeps as a
// bare GenericParam name for the common `Array[String]` spelling or as a type expression.
func (r *Result) resolveConcreteReceiverType(f FileID, scope ScopeID, bn syntax.NodeID) TypeID {
	t := r.tree(f)
	if t.Kind(bn) == syntax.TypePath {
		return r.resolveType(f, scope, bn, posTypeArg)
	}
	name := t.View(bn).AsGenericParam().Name().Text()
	b, _, ok := r.lookup(scope, name)
	if !ok || b.Ent == 0 {
		r.errUnresolvedName(f, bn, name)
		return TyPoison
	}
	ent := r.follow(b.Ent)
	r.Files[f].Uses[bn] = ent
	e := &r.Entities[ent]
	switch e.Kind {
	case EntAlias:
		if len(r.aliasParams[ent]) > 0 {
			r.errAt(f, bn, cTypeArgsMissing, e.Name)
			return TyPoison
		}
		return r.aliasType(ent)
	case EntType:
		info := r.typeDecl(ent)
		if e.Type != 0 && len(info.Params) == 0 {
			return e.Type
		}
		if len(info.Params) > 0 {
			r.errAt(f, bn, cTypeArgsMissing, e.Name)
			return TyPoison
		}
		return r.Types.Named(ent, nil)
	case EntInterface:
		if len(r.iface(ent).Params) > 0 {
			r.errAt(f, bn, cTypeArgsMissing, e.Name)
			return TyPoison
		}
		if !r.objectSafe(ent) {
			r.errAt(f, bn, cIfaceNotObjectSafe, e.Name, r.iface(ent).ObjectSafeWhy)
			return TyPoison
		}
		return r.Types.Iface(ent, nil)
	default:
		r.errAt(f, bn, cNotAType, e.Name, "a "+e.Kind.String())
		return TyPoison
	}
}

// isConcreteReceiverType reports a type with no parameters, constants or inference variables.
func (r *Result) isConcreteReceiverType(t TypeID) bool {
	if t == 0 || t == TyPoison {
		return false
	}
	n := r.Types.Node(t)
	switch n.Kind {
	case KPrim:
		return true
	case KNamed, KIface:
		for _, a := range n.Args {
			if !r.isConcreteReceiverType(a) {
				return false
			}
		}
		return true
	case KRef, KPtr:
		return r.isConcreteReceiverType(n.Elem)
	}
	return false
}

// memberApplies reports whether member m's concrete receiver condition accepts t.
func (r *Result) memberApplies(t TypeID, m EntityID) bool {
	pat := r.Fn(m).RecvPattern
	if pat == 0 {
		return true
	}
	for r.Types.Kind(t) == KRef {
		t = r.Types.Node(t).Elem
	}
	return r.Types.SameIgnoringEscaping(t, pat)
}

// anyMemberApplies reports whether set has any member applicable to t.
func (r *Result) anyMemberApplies(t TypeID, set OverloadSetID) bool {
	for _, m := range r.Overloads[set].Members {
		if r.memberApplies(t, m) {
			return true
		}
	}
	return false
}
