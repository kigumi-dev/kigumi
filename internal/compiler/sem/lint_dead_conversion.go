package sem

import (
	"math/big"
	"strings"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

const (
	convShapeLength    = "length"
	convShapeIndex     = "index"
	convShapeNarrowing = "narrowing"
	convShapeGuarded   = "guarded"
)

// deadConv is one `e.toX() || <literal>` site whose fallback is dead or hides a negative index.
type deadConv struct {
	File    FileID
	Node    syntax.NodeID
	Site    string
	Shape   string
	Why     string
	Rewrite string
	Fix     string
}

var indexMethods = map[string]bool{
	"get": true, "with": true, "withMut": true, "at": true, "set": true, "swap": true,
	"slice": true, "sliceBytes": true, "remove": true, "insert": true,
}

// Opt-in (Module.Lint) unlike W600-W602: std and the fixtures still hold hundreds of unmigrated sites.
func (r *Result) reportDeadConversions() {
	if !r.mod.Lint {
		return
	}
	for _, d := range r.deadConversions(false) {
		msg := []any{d.Site, d.Shape, d.Why, d.Rewrite}
		if d.Fix == "" {
			r.errAt(d.File, d.Node, cDeadConvFallback, msg...)
			continue
		}
		fix := r.replaceFix(d.File, d.Node, "Rewrite the conversion", d.Fix)
		r.errFix(d.File, d.Node, fix, cDeadConvFallback, msg...)
	}
}

func (r *Result) deadConversions(includeStd bool) []deadConv {
	var out []deadConv
	for f := 1; f < len(r.Files); f++ {
		fi := &r.Files[f]
		if fi.Tree == nil || r.Packages[fi.Pkg].Std && !includeStd {
			continue
		}
		w := convWalk{r: r, f: FileID(f), t: fi.Tree}
		w.walk(fi.Tree.Root)
		out = append(out, w.out...)
	}
	return out
}

type convWalk struct {
	r     *Result
	f     FileID
	t     *syntax.Tree
	stack []syntax.NodeID
	out   []deadConv
}

func (w *convWalk) walk(n syntax.NodeID) {
	if n == 0 || w.t.Kind(n) == syntax.TestDecl {
		return
	}
	if w.t.Kind(n) == syntax.Binary {
		w.fallback(n)
	}
	w.stack = append(w.stack, n)
	for c := range w.t.View(n).Children() {
		w.walk(c.ID())
	}
	w.stack = w.stack[:len(w.stack)-1]
}

// operand is the text of n as a receiver; a Paren node's span leaves its brackets out.
func (w *convWalk) operand(n syntax.NodeID) string {
	if w.t.Kind(n) == syntax.Paren {
		return "(" + w.src(w.t.Unparen(n)) + ")"
	}
	return w.src(n)
}

func (w *convWalk) src(n syntax.NodeID) string {
	sp := w.t.Span(n)
	return string(w.t.File.Src[sp.Start:sp.End])
}

// conversion matches `base.toX()` calling a std checked conversion and returns the receiver, the target type and the callee name.
func (w *convWalk) conversion(n syntax.NodeID) (base syntax.NodeID, target TypeID, name string, ok bool) {
	r := w.r
	n = w.t.Unparen(n)
	if w.t.Kind(n) != syntax.CallExpr {
		return
	}
	call, has := r.Files[w.f].Calls[n]
	if !has || call.Callee == 0 || r.Entities[call.Callee].Kind != EntFn || !r.Packages[r.Entities[call.Callee].Pkg].Std {
		return
	}
	name = r.Entities[call.Callee].Name
	callee := w.t.View(n).AsCall().Callee()
	if !strings.HasPrefix(name, "to") || callee.Kind() != syntax.MemberExpr {
		return
	}
	elem, isOpt := r.Types.IsOption(r.Files[w.f].Types[n])
	if !isOpt || !r.Types.IsInteger(elem) {
		return
	}
	base = callee.AsMember().Base().ID()
	if !r.Types.IsInteger(r.Files[w.f].Types[base]) {
		return
	}
	return base, elem, name, true
}

func (w *convWalk) fallback(n syntax.NodeID) {
	r := w.r
	b := w.t.View(n).AsBinary()
	if b.Op().Kind() != token.OrOr || !w.intLiteral(b.Right().ID()) {
		return
	}
	lhs := b.Left().ID()
	base, target, name, ok := w.conversion(lhs)
	if !ok {
		return
	}
	site := w.src(n)
	rhs := w.src(b.Right().ID())
	lo, hi := w.rangeOf(base)
	tlo, thi := w.typeRange(target)
	fits := lo.Cmp(tlo) >= 0 && hi.Cmp(thi) <= 0
	srcType := r.Files[w.f].Types[base]
	add := func(shape, why, rewrite, fix string) {
		w.out = append(w.out, deadConv{File: w.f, Node: n, Site: site, Shape: shape, Why: why, Rewrite: rewrite, Fix: fix})
	}
	tname := r.TypeString(target)
	baseText := w.operand(base)
	switch {
	case name == "toInt" && w.isLenCall(base):
		fix := ""
		recv := w.t.View(w.t.Unparen(base)).AsCall().Callee().AsMember().Base().ID()
		if rt := r.Files[w.f].Types[recv]; rt != 0 && r.memberSet(derefType(r, rt), "count") != 0 {
			fix = w.operand(recv) + ".count()"
		}
		add(convShapeLength, "a length always fits `Int`", "use `.count()`, the length as `Int`", fix)
	case fits && target == TyUsize && srcType == TyI64:
		add(convShapeIndex, "the value is never negative and fits `usize`", "use `.toIndex()`, which cannot fail", baseText+".toIndex()")
	case fits:
		add(convShapeNarrowing, "the value always fits `"+tname+"`", "keep the low bits with `.truncate["+tname+"]()`", baseText+".truncate["+tname+"]()")
	case w.guardFits(base, tlo, thi):
		add(convShapeGuarded, "the enclosing range check already makes the value fit `"+tname+"`", "state that a misfit is a bug with `|| fail`, or keep the low bits with `.truncate["+tname+"]()`", "")
	case w.indexPosition(n) && target == TyUsize && srcType == TyI64 && w.isZero(b.Right().ID()):
		add(convShapeIndex, "a negative value falls back to `"+rhs+"`, which is a valid element", "use `.toIndex()`; a negative value is out of range", "")
	}
}

func derefType(r *Result, t TypeID) TypeID {
	if r.Types.Kind(t) == KRef {
		return r.Types.Node(t).Elem
	}
	return t
}

func (w *convWalk) isLenCall(n syntax.NodeID) bool {
	n = w.t.Unparen(n)
	if w.t.Kind(n) != syntax.CallExpr {
		return false
	}
	call, ok := w.r.Files[w.f].Calls[n]
	if !ok || call.Callee == 0 || w.r.Entities[call.Callee].Kind != EntFn {
		return false
	}
	e := &w.r.Entities[call.Callee]
	return w.r.Packages[e.Pkg].Std && (e.Name == "len" || e.Name == "count") && w.t.View(n).AsCall().Callee().Kind() == syntax.MemberExpr
}

func (w *convWalk) intLiteral(n syntax.NodeID) bool {
	_, ok := w.litValue(n)
	return ok
}

func (w *convWalk) isZero(n syntax.NodeID) bool {
	v, ok := w.litValue(n)
	return ok && v.Sign() == 0
}

func (w *convWalk) litValue(n syntax.NodeID) (*big.Int, bool) {
	n = w.t.Unparen(n)
	switch w.t.Kind(n) {
	case syntax.IntLit:
		text := strings.ReplaceAll(w.t.View(n).Tok().Text(), "_", "")
		v, ok := new(big.Int).SetString(text, 0)
		return v, ok
	case syntax.Unary:
		u := w.t.View(n).AsUnary()
		if u.Op().Kind() != token.Minus {
			return nil, false
		}
		if v, ok := w.litValue(u.Operand().ID()); ok {
			return v.Neg(v), true
		}
	}
	return nil, false
}

// typeRange is the value range of an integer type on the target.
func (w *convWalk) typeRange(t TypeID) (lo, hi *big.Int) {
	tt := w.r.Types
	bits := tt.Bits(t, tt.PtrBits())
	one := big.NewInt(1)
	if tt.IsSigned(t) {
		half := new(big.Int).Lsh(one, uint(bits-1))
		return new(big.Int).Neg(half), half.Sub(half, one)
	}
	return new(big.Int), new(big.Int).Sub(new(big.Int).Lsh(one, uint(bits)), one)
}

var isizeMax = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 63), big.NewInt(1))

// rangeOf bounds an integer expression from literals, consts, masks, remainders, right shifts and lengths, falling back to its type.
func (w *convWalk) rangeOf(n syntax.NodeID) (lo, hi *big.Int) {
	n = w.t.Unparen(n)
	if v, ok := w.litValue(n); ok {
		return v, v
	}
	tlo, thi := w.typeRange(w.r.Files[w.f].Types[n])
	switch w.t.Kind(n) {
	case syntax.CallExpr:
		if w.isLenCall(n) {
			return new(big.Int), isizeMax
		}
	case syntax.Ident:
		if ent := w.r.Files[w.f].Uses[n]; ent != 0 && w.r.Entities[ent].Kind == EntConst {
			if v := w.r.constInfo(ent).Value; v.Kind == constInt && v.Int != nil {
				return v.Int, v.Int
			}
		}
	case syntax.Binary:
		b := w.t.View(n).AsBinary()
		llo, lhi := w.rangeOf(b.Left().ID())
		rlo, rhi := w.rangeOf(b.Right().ID())
		switch b.Op().Kind() {
		case token.Amp:
			switch {
			case llo.Sign() >= 0 && rlo.Sign() >= 0:
				return new(big.Int), minInt(lhi, rhi)
			case llo.Sign() >= 0:
				return new(big.Int), lhi
			case rlo.Sign() >= 0:
				return new(big.Int), rhi
			}
		case token.Percent:
			if llo.Sign() >= 0 && rlo.Sign() > 0 {
				return new(big.Int), minInt(lhi, new(big.Int).Sub(rhi, big.NewInt(1)))
			}
		case token.Shr:
			if k, ok := w.litValue(b.Right().ID()); ok && k.Sign() >= 0 && k.IsInt64() && k.Int64() < 128 {
				return new(big.Int).Rsh(llo, uint(k.Int64())), new(big.Int).Rsh(lhi, uint(k.Int64()))
			}
		}
	}
	return tlo, thi
}

func minInt(a, b *big.Int) *big.Int {
	if a.Cmp(b) < 0 {
		return a
	}
	return b
}

// indexPosition reports that n is an index operand or an argument of an indexing std method.
func (w *convWalk) indexPosition(n syntax.NodeID) bool {
	i := len(w.stack) - 1
	for i >= 0 && w.t.Kind(w.stack[i]) == syntax.List {
		i--
	}
	if i < 0 {
		return false
	}
	parent := w.stack[i]
	switch w.t.Kind(parent) {
	case syntax.BracketExpr:
		return w.t.View(parent).AsBracket().Base().ID() != n
	case syntax.CallExpr:
		call := w.t.View(parent).AsCall()
		callee := call.Callee()
		if callee.ID() == n || callee.Kind() != syntax.MemberExpr {
			return false
		}
		if !indexMethods[callee.AsMember().Member().Text()] {
			return false
		}
		recv := derefType(w.r, w.r.Files[w.f].Types[callee.AsMember().Base().ID()])
		return w.isSequence(recv)
	}
	return false
}

func (w *convWalk) guardFits(base syntax.NodeID, tlo, thi *big.Int) bool {
	lo, hi := w.guardRange(base)
	return lo != nil && lo.Cmp(tlo) >= 0 && hi.Cmp(thi) <= 0
}

// guardRange bounds base by the comparisons of the `if` conditions that enclose the fallback in their then branch.
func (w *convWalk) guardRange(base syntax.NodeID) (lo, hi *big.Int) {
	b := w.t.Unparen(base)
	if w.t.Kind(b) != syntax.Ident {
		return nil, nil
	}
	want := w.r.Files[w.f].Uses[b]
	if want == 0 || w.r.Entities[want].Flags&EfMut != 0 {
		return nil, nil
	}
	lo, hi = w.rangeOf(base)
	found := false
	for i := len(w.stack) - 1; i >= 0; i-- {
		if w.t.Kind(w.stack[i]) != syntax.IfExpr || i+1 >= len(w.stack) {
			continue
		}
		iv := w.t.View(w.stack[i]).AsIf()
		if iv.Then().ID() != w.stack[i+1] {
			continue
		}
		w.collectBounds(iv.Cond().ID(), want, &lo, &hi, &found)
	}
	if !found {
		return nil, nil
	}
	return lo, hi
}

func (w *convWalk) collectBounds(n syntax.NodeID, want EntityID, lo, hi **big.Int, found *bool) {
	n = w.t.Unparen(n)
	if w.t.Kind(n) != syntax.Binary {
		return
	}
	b := w.t.View(n).AsBinary()
	if b.Op().Kind() == token.AndAnd {
		w.collectBounds(b.Left().ID(), want, lo, hi, found)
		w.collectBounds(b.Right().ID(), want, lo, hi, found)
		return
	}
	one := big.NewInt(1)
	if l := w.t.Unparen(b.Left().ID()); w.t.Kind(l) == syntax.Ident && w.r.Files[w.f].Uses[l] == want {
		c, ok := w.litValue(b.Right().ID())
		if !ok {
			return
		}
		switch b.Op().Kind() {
		case token.Lt:
			*hi, *found = minInt(*hi, new(big.Int).Sub(c, one)), true
		case token.LtEq:
			*hi, *found = minInt(*hi, c), true
		case token.Gt:
			*lo, *found = maxInt(*lo, new(big.Int).Add(c, one)), true
		case token.GtEq:
			*lo, *found = maxInt(*lo, c), true
		}
	}
}

func maxInt(a, b *big.Int) *big.Int {
	if a.Cmp(b) > 0 {
		return a
	}
	return b
}

// isSequence reports an array-like receiver whose get/set/slice methods take an index.
func (w *convWalk) isSequence(t TypeID) bool {
	name := w.r.TypeString(t)
	if i := strings.IndexByte(name, '['); i > 0 {
		name = name[:i]
	}
	switch name {
	case "Array", "BoundedArray", "String", "Bytes", "ByteBuffer", "StringBuilder", "Block", "OsString", "SecretBuffer":
		return true
	}
	return strings.HasPrefix(name, "[") || strings.HasPrefix(w.r.TypeString(t), "[")
}
