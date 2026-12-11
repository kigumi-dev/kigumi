package sem

import "kigumi/internal/compiler/syntax"

// checkAbiTypes keeps C signatures to what the C ABI can carry.
func (r *Result) checkAbiTypes(f FileID, n syntax.NodeID, s fnSlots, params []TypeID, ret TypeID, extern bool) {
	t := r.tree(f)
	i := 0
	for p := range t.List(s.Params).IDs() {
		ps := param(t, p)
		if ps.Flags&syntax.FlagSelf != 0 || ps.Type == 0 {
			continue
		}
		if extern && i < len(params) && r.errBitPattern(f, ps.Type, params[i]) {
			i++
			continue
		}
		if i < len(params) && !r.abiSafe(params[i]) {
			r.errAt(f, ps.Type, r.abiCode(params[i], cAbiType), r.TypeString(params[i]))
		}
		i++
	}
	if ret != TyUnit && ret != TyNever && !r.abiSafe(ret) {
		at := s.Ret
		if at == 0 {
			at = n
		}
		r.errAt(f, at, r.abiCode(ret, cAbiType), r.TypeString(ret))
	}
}

func (r *Result) abiSafe(t TypeID) bool {
	tt := r.Types
	if t == TyPoison || t == TyBool || r.cScalar(t) || tt.Kind(t) == KPtr || tt.IsCFn(t) || r.cRecord(t) {
		return true
	}
	if n := tt.Node(t); n.Kind == KNamed && r.typeDecl(n.Ent).Form == FormDefined {
		return r.abiSafe(r.underlyingRepr(t))
	}
	return false
}

// cNumeric is a number every C target can carry; see cScalar for what a
// particular target's C compiler adds.
func (r *Result) cNumeric(t TypeID) bool { return r.Types.IsNumeric(t) && !r.wideInt(t) }

// cScalar is a number C can carry on this target: i128 and u128 are
// __int128 wherever the C compiler has it, which every 64-bit target here
// does.
func (r *Result) cScalar(t TypeID) bool { return r.cNumeric(t) || r.wideInt(t) && r.cHasInt128() }

// wideInt reports whether t is i128 or u128, or is defined over one.
func (r *Result) wideInt(t TypeID) bool {
	u := r.underlyingRepr(t)
	return u == TyI128 || u == TyU128
}

// abiCode picks the diagnostic for a type a C position refuses: a 128-bit
// integer on a target whose C has no __int128 gets its own.
func (r *Result) abiCode(t TypeID, c Code) Code {
	if r.wideInt(t) && !r.cHasInt128() {
		return cInt128Unsupported
	}
	return c
}

// cRecord reports whether t is a user record with a C layout, which the C
// ABI moves by value.
func (r *Result) cRecord(t TypeID) bool {
	n := r.Types.Node(t)
	return n.Kind == KNamed && r.Entities[n.Ent].File != 0 && r.typeDecl(n.Ent).Layout != ""
}
