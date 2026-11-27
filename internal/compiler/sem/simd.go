package sem

import (
	"fmt"
	"math/big"

	"kigumi/internal/compiler/syntax"
)

// SimdVecBits is the width every Vec[T, N] instantiates to: one vector register.
const SimdVecBits = 128

// SimdElem reports whether t is a lane type a 128-bit vector holds on every
// supported target.
func (r *Result) SimdElem(t TypeID) bool {
	switch t {
	case TyI8, TyU8, TyI16, TyU16, TyI32, TyU32, TyI64, TyU64, TyF32, TyF64:
		return true
	}
	return false
}

// SimdVecShapeBig recognizes std/simd's Vec[elem, N] with N a literal length
// and returns that length at full width: a usize above math.MaxInt64 is still
// the lane count it spells, so the shape check cannot be fooled by a wrap.
func (r *Result) SimdVecShapeBig(t TypeID) (elem TypeID, n *big.Int, ok bool) {
	tt := r.Types
	if t == 0 || tt.Kind(t) != KNamed {
		return 0, nil, false
	}
	node := tt.Node(t)
	ent := r.langItem(0, 0, "Vec")
	if ent == 0 || node.Ent != ent || len(node.Args) != 2 || !tt.IsConst(node.Args[1]) {
		return 0, nil, false
	}
	v, _ := tt.ConstValueBig(node.Args[1])
	return node.Args[0], v, true
}

// SimdVecShape is SimdVecShapeBig for the back ends, whose lane counts are
// int64: a length no int64 can hold never reaches one, because
// SimdVecProblem has already rejected it.
func (r *Result) SimdVecShape(t TypeID) (elem TypeID, n int64, ok bool) {
	elem, v, ok := r.SimdVecShapeBig(t)
	if !ok || v.Sign() < 0 || !v.IsInt64() {
		return 0, 0, false
	}
	return elem, v.Int64(), true
}

// SimdVecProblem says why t cannot be a 128-bit vector, or "" when it can or
// is not a Vec at all. An open type parameter or const is left to the call
// site that instantiates it.
func (r *Result) SimdVecProblem(t TypeID) string {
	elem, n, ok := r.SimdVecShapeBig(t)
	if !ok || elem == 0 {
		return ""
	}
	if r.Types.Kind(elem) == KParam || r.Types.Kind(elem) == KVar {
		return ""
	}
	if !r.SimdElem(elem) {
		return fmt.Sprintf("`%s` is not a lane type; use i8, i16, i32, i64, u8, u16, u32, u64, f32 or f64", r.TypeString(elem))
	}
	bits := new(big.Int).Mul(big.NewInt(int64(r.Types.Width(elem))), n)
	if bits.Cmp(big.NewInt(SimdVecBits)) != 0 {
		return fmt.Sprintf("it is %s bits, but a vector holds exactly %d", bits.String(), SimdVecBits)
	}
	return ""
}

// checkSimdVectors rejects a std/simd call whose instantiated signature names
// a Vec that no 128-bit register can hold, before the backend has to.
func (c *checker) checkSimdVectors(n syntax.NodeID, sig, recv TypeID) {
	r := c.r
	seen := map[TypeID]bool{}
	var walk func(TypeID)
	walk = func(t TypeID) {
		if t == 0 || seen[t] {
			return
		}
		seen[t] = true
		if why := r.SimdVecProblem(t); why != "" {
			c.errAt(n, cSimdShape, r.TypeString(t), why)
			return
		}
		for _, a := range r.Types.Node(t).Args {
			walk(a)
		}
		walk(r.Types.Node(t).Elem)
	}
	walk(recv)
	walk(sig)
}

// inStdSimd reports whether fn is declared in std/simd, the only package
// whose call signatures the vector shape rule checks.
func (r *Result) inStdSimd(fn EntityID) bool {
	e := r.Entity(fn)
	return e.Kind == EntFn && r.Packages[e.Pkg].Path == "std/simd"
}
