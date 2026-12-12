package sem

import "kigumi/internal/compiler/syntax"

// resolveArrayType resolves `[T; N]` to the prelude's array type.
func (r *Result) resolveArrayType(f FileID, scope ScopeID, n syntax.NodeID, pos typePos) TypeID {
	a := r.tree(f).View(n).AsTypeArray()
	fixed := r.langItem(f, n, arrayTypeKey)
	if fixed == 0 || !a.Len().Valid() {
		return TyPoison
	}
	params := r.typeDecl(fixed).Params
	before := r.borrowArgs.borrowErrs
	args := []TypeID{
		r.resolveGenericArg(f, scope, a.Elem().ID(), entAt(params, 0), posTypeArg),
		r.resolveGenericArg(f, scope, a.Len().ID(), entAt(params, 1), posTypeArg),
	}
	r.Files[f].Uses[n] = fixed
	r.noteWrittenArgs(f, n, fixed, args, before)
	r.checkArrayLen(f, a.Len().ID(), args[1])
	r.checkLifetimeEscapeArgs(f, n, fixed, args)
	r.checkTaskEscapeArgs(f, n, fixed, args)
	return r.instantiateTypeEntity(f, n, fixed, args, pos)
}

// arrayTypeParts splits an expression spelled `[T; N]` into T and N; a type argument written in
// expression position parses as the repeat literal.
func arrayTypeParts(t *syntax.Tree, n syntax.NodeID) (elem, count syntax.NodeID, ok bool) {
	if t.Kind(n) != syntax.CallExpr {
		return 0, 0, false
	}
	call := t.View(n).AsCall()
	if call.Callee().Kind() != syntax.ArrayCtor || !call.Callee().AsArrayCtor().Len().Valid() || call.Args().Len() != 1 {
		return 0, 0, false
	}
	return call.Args().At(0).ID(), call.Callee().AsArrayCtor().Len().ID(), true
}

// exprAsArrayType is exprAsTypeRef for `[T; N]`.
func (r *Result) exprAsArrayType(f FileID, scope ScopeID, n syntax.NodeID) (EntityID, []TypeID, bool) {
	elem, count, ok := arrayTypeParts(r.tree(f), n)
	if !ok {
		return 0, nil, false
	}
	fixed := r.langItem(f, n, arrayTypeKey)
	if fixed == 0 {
		return 0, nil, false
	}
	params := r.typeDecl(fixed).Params
	r.Files[f].Uses[n] = fixed
	return fixed, []TypeID{r.exprAsType(f, scope, elem), r.resolveExprGenericArg(f, scope, count, entAt(params, 1))}, true
}

// One word per element must stay inside what an allocation can name.
const maxArrayLen = 1 << 48

func (r *Result) checkArrayLen(f FileID, n syntax.NodeID, count TypeID) {
	if count == 0 || !r.Types.IsConst(count) {
		return
	}
	if v, _ := r.Types.ConstValue(count); v < 0 || v > maxArrayLen {
		r.errAt(f, n, cArrayLenTooLarge, uint64(v), uint64(maxArrayLen))
	}
}
