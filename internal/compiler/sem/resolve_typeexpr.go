package sem

import "kigumi/internal/compiler/syntax"

// Borrows are only legal in parameter and local positions.
type typePos uint8

const (
	posParam typePos = iota
	posLocal
	posReturn
	posField
	posPayload
	posTypeArg
	posAlias
	posConstraint
	posConst
	posDefined
)

// posWrapped marks an Option, Result or tuple argument: a borrow there is judged by its holder's position.
const posWrapped typePos = 1 << 7

func (p typePos) base() typePos { return p &^ posWrapped }

// wrap is the position of an argument of an Option, Result or tuple sitting at p.
func (p typePos) wrap() typePos { return p | posWrapped }

var typePosNames = [...]string{
	"parameter types", "local types", "return types", "field types", "variant payloads",
	"type arguments", "alias targets", "constraints", "const types", "defined type targets",
}

// Failures are reported once and yield TyPoison.
func (r *Result) resolveType(f FileID, scope ScopeID, n syntax.NodeID, pos typePos) TypeID {
	if n == 0 {
		return TyPoison
	}
	t := r.tree(f)
	node := t.View(n)
	var out TypeID
	switch node.Kind() {
	case syntax.TypePath:
		out = r.resolveTypePath(f, scope, n, pos)
	case syntax.TypeOptional:
		out = r.Types.Option(r.resolveType(f, scope, node.AsTypeOptional().Inner().ID(), pos.wrap()))
	case syntax.TypeResult:
		out = r.Types.Result(r.resolveType(f, scope, node.AsTypeResult().Inner().ID(), pos.wrap()), r.Types.errorType())
	case syntax.TypeFn:
		out = r.resolveFnType(f, scope, n)
	case syntax.TypePtr:
		ptr := node.AsTypePtr()
		out = r.Types.Ptr(r.resolveType(f, scope, ptr.Pointee().ID(), posTypeArg), ptr.Flags()&syntax.FlagMut != 0)
	case syntax.TypeRef:
		out = r.resolveRefType(f, scope, n, node.AsTypeRef(), pos)
	case syntax.Paren:
		out = r.resolveType(f, scope, node.AsParen().Inner().ID(), pos)
	case syntax.TypeTuple:
		out = r.resolveTupleType(f, scope, n, pos)
	case syntax.TypeArray:
		out = r.resolveArrayType(f, scope, n, pos)
	default:
		r.errAt(f, n, cNotAType, "this", "an expression")
		out = TyPoison
	}
	r.Files[f].Types[n] = out
	return out
}

func (r *Result) resolveFnType(f FileID, scope ScopeID, n syntax.NodeID) TypeID {
	saved := r.retRefs
	r.retRefs = nil
	defer func() { r.retRefs = saved }()
	t := r.tree(f)
	s := fnType(t, n)
	var params []TypeID
	var marked []bool
	list := t.List(s.Params)
	variadic := s.Flags&syntax.FlagVariadic != 0 && s.Abi == 0 && list.Len() > 0
	for i, p := range list.EnumerateIDs() {
		pt := r.refTypeSlot(f, scope, p, r.resolveType(f, scope, p, posParam))
		ok := false
		if s.Flags&(syntax.FlagEscapingParam0<<i) != 0 {
			pt, ok = r.escapingParamType(f, p, pt)
		}
		if variadic && i == list.Len()-1 {
			pt = r.Types.Named(r.Types.arrayEnt, []TypeID{r.Types.WithoutEscaping(pt)})
		}
		params = append(params, pt)
		marked = append(marked, ok)
	}
	ret := r.resolveType(f, scope, s.Ret, posReturn)
	if s.Abi != 0 {
		return r.resolveCFnType(f, n, s, params, ret)
	}
	if mask := r.escapingMarks(params, marked); mask != "" {
		return r.Types.WithEscParams(r.resolveFnShape(s, params, ret, variadic), mask)
	}
	return r.resolveFnShape(s, params, ret, variadic)
}

func (r *Result) resolveFnShape(s fnTypeSlots, params []TypeID, ret TypeID, variadic bool) TypeID {
	eff := Effects(s.Mods) & (EffPure | EffNoalloc | EffUnsafe)
	escaping := s.Flags&syntax.FlagEscaping != 0
	switch {
	case s.Mods&syntax.ModPureVar != 0:
		if escaping {
			return r.Types.FnEscaping(params, ret, eff, variadic, true)
		}
		return r.Types.FnEffectPoly(params, ret, eff, variadic)
	case escaping:
		return r.Types.FnEscaping(params, ret, eff, variadic, false)
	default:
		return r.Types.Fn(params, ret, eff, variadic)
	}
}

// extern(C) fn types forbid effect modifiers and require ABI-safe
// parameters and result.
func (r *Result) resolveCFnType(f FileID, n syntax.NodeID, s fnTypeSlots, params []TypeID, ret TypeID) TypeID {
	t := r.tree(f)
	if name := t.TokText(s.Abi); name != "C" {
		r.errAt(f, n, cAbiUnknown, name)
	}
	switch {
	case s.Mods&syntax.ModPureVar != 0:
		r.errAt(f, n, cCFnTypeMods, "pure?")
	case Effects(s.Mods) != 0:
		r.errAt(f, n, cCFnTypeMods, effectsText(Effects(s.Mods)))
	}
	for i, p := range t.List(s.Params).EnumerateIDs() {
		if !r.abiSafe(params[i]) {
			r.errAt(f, p, r.abiCode(params[i], cAbiType), r.TypeString(params[i]))
		}
	}
	if ret != TyUnit && !r.abiSafe(ret) {
		r.errAt(f, s.Ret, r.abiCode(ret, cAbiType), r.TypeString(ret))
	}
	return r.Types.FnCPtr(params, ret, s.Flags&syntax.FlagVariadic != 0)
}
