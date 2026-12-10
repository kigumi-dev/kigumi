package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// fallback admits `a || b` only when both sides borrow the same owners, or b leaves (`return`, `fail`, a panic).
func (w *carrierCheck) fallback(p syntax.NodeID) string {
	c := w.c
	b := c.t.View(p).AsBinary()
	if b.Op().Kind() != token.OrOr {
		return "used with an operator"
	}
	right := b.Right().ID()
	if c.vars.resolve(c.info.Types[right]) == TyNever {
		return ""
	}
	l, lok := w.owners(b.Left().ID())
	r, rok := w.owners(right)
	slices.Sort(l)
	slices.Sort(r)
	if !lok || !rok || !slices.Equal(slices.Compact(l), slices.Compact(r)) {
		return "combined by `||` with a value borrowing another owner"
	}
	return ""
}

// owners are the locals and parameters a borrow-carrying expression borrows from; false when they cannot be named.
func (w *carrierCheck) owners(n syntax.NodeID) ([]EntityID, bool) {
	c := w.c
	n = c.t.Unparen(n)
	switch c.t.Kind(n) {
	case syntax.BorrowExpr:
		if root := c.rootOf(c.t.View(n).AsBorrow().Operand().ID()); root != 0 {
			return []EntityID{root}, true
		}
	case syntax.Ident:
		ent := c.info.Uses[n]
		if ent != 0 && c.r.Entities[ent].Kind == EntParam {
			return []EntityID{ent}, true
		}
		if init, ok := c.letInit[ent]; ok {
			return w.owners(init)
		}
	case syntax.TryExpr, syntax.MemberExpr, syntax.OptMemberExpr:
		return w.owners(c.t.View(n).Base().ID())
	case syntax.Binary:
		b := c.t.View(n).AsBinary()
		return w.joinOwners(b.Left().ID(), b.Right().ID())
	case syntax.TupleLit:
		return w.joinOwners(c.t.List(n).AppendIDs(nil)...)
	case syntax.CallExpr, syntax.WsCallExpr:
		return w.callOwners(n)
	}
	return nil, false
}

// callOwners are the owners of a call's borrow-carrying arguments, the method receiver included.
func (w *carrierCheck) callOwners(n syntax.NodeID) ([]EntityID, bool) {
	c := w.c
	call := c.t.View(n).AsCallLike()
	var parts []syntax.NodeID
	if callee := call.Callee(); callee.Kind() == syntax.MemberExpr && c.info.Calls[n].Kind == CallMethod {
		parts = append(parts, callee.AsMember().Base().ID())
	}
	for a := range call.Args().Views() {
		parts = append(parts, a.ArgValue().ID())
	}
	var borrowing []syntax.NodeID
	for _, a := range parts {
		if c.r.Types.CarriesBorrow(c.vars.resolve(c.info.Types[a])) {
			borrowing = append(borrowing, a)
		}
	}
	if len(borrowing) == 0 {
		return nil, false
	}
	return w.joinOwners(borrowing...)
}

func (w *carrierCheck) joinOwners(ns ...syntax.NodeID) ([]EntityID, bool) {
	var out []EntityID
	for _, n := range ns {
		if !w.c.r.Types.CarriesBorrow(w.c.vars.resolve(w.c.info.Types[n])) && w.c.t.Kind(w.c.t.Unparen(n)) != syntax.BorrowExpr {
			continue
		}
		got, ok := w.owners(n)
		if !ok {
			return nil, false
		}
		out = append(out, got...)
	}
	return out, len(out) > 0
}
