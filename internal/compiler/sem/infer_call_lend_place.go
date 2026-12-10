package sem

import "kigumi/internal/compiler/syntax"

// lentCall is the call an argument's inserted borrow lasts for; callee is empty when the callee is not a name, and want is
// the parameter type the borrow had before it was lent in place.
type lentCall struct {
	call   syntax.NodeID
	callee string
	want   TypeID
}

// callRecv is the receiver of the method call checkArgs is checking, which checkArgs itself does not see.
type callRecv struct {
	base syntax.NodeID
	kind RecvKind
}

// lendArgPlaces lends a Copy argument's own place to its `&T` parameter, as `&place` would, instead of a temporary copy.
// MIR downgrades a lend the borrow checker rejects back to the copy; a future may keep the borrow, so it keeps the copy.
func (c *checker) lendArgPlaces(call syntax.NodeID, args []syntax.NodeID, keepCopy bool, recv callRecv) {
	keepCopy = keepCopy || c.compileTime()
	for _, a := range args {
		a = c.t.Unparen(a)
		co, ok := c.info.Coerce[a]
		if !ok || len(co.Steps) != 1 || co.Steps[0].Kind != CoBorrow {
			continue
		}
		if c.r.insertedBorrows == nil {
			c.r.insertedBorrows = map[lendSite]lentCall{}
		}
		c.r.insertedBorrows[lendSite{c.f, a}] = lentCall{call, c.calleeLabel(call), c.vars.resolve(co.Steps[0].To)}
		if keepCopy || !c.lendablePlace(a) || c.writesReceiverOf(recv, a) {
			continue
		}
		co.Steps = []CoStep{{CoLendPlace, c.r.Types.Ref(c.vars.resolve(c.info.Types[a]), false)}}
		c.info.Coerce[a] = co
	}
}

// compileTime reports code the compiler runs itself: a comptime block or a const / static initializer. MIR lowers it
// once and never again, so it keeps the copy.
func (c *checker) compileTime() bool {
	return c.comptimeAt > 0 || c.fn != 0 && c.r.Entities[c.fn].Kind == EntFn && c.r.Fn(c.fn).InitOf != 0
}

// writesReceiverOf reports an argument rooted where a `mut self` or `move self` receiver of the same call is, which
// the borrow checker does not see the call write while the argument is lent.
func (c *checker) writesReceiverOf(recv callRecv, a syntax.NodeID) bool {
	if recv.base == 0 || recv.kind != RecvMut && recv.kind != RecvMove {
		return false
	}
	root := c.rootOf(a)
	return root != 0 && root == c.rootOf(recv.base)
}

// lendablePlace is a local or parameter this body owns, or a field or array element of one, reached through no
// borrow: the borrow checker sees every alias of such a place.
func (c *checker) lendablePlace(n syntax.NodeID) bool {
	for {
		switch c.t.Kind(n) {
		case syntax.Paren:
		case syntax.MemberExpr:
			if use := c.info.Uses[n]; use == 0 || c.r.Entities[use].Kind != EntField && c.r.Entities[use].Kind != EntType || c.throughBorrow(n) {
				return false
			}
		case syntax.BracketExpr:
			if c.bracketKind(n) != bracketElement || c.throughBorrow(n) {
				return false
			}
		case syntax.Ident:
			return c.ownedBinding(n)
		default:
			return false
		}
		n = c.t.View(n).Base().ID()
	}
}

func (c *checker) throughBorrow(n syntax.NodeID) bool {
	return c.r.Types.Kind(c.vars.resolve(c.info.Types[c.t.View(n).Base().ID()])) == KRef
}

// ownedBinding is a local or parameter holding its value itself: not a borrow, a borrowed `self`, or a local a
// closure captured from the body around it.
func (c *checker) ownedBinding(n syntax.NodeID) bool {
	ent := c.info.Uses[n]
	if ent == 0 || c.r.Entities[ent].Kind != EntLocal && c.r.Entities[ent].Kind != EntParam || c.capturedHere(ent) {
		return false
	}
	e := &c.r.Entities[ent]
	return c.r.Types.Kind(c.vars.resolve(e.Type)) != KRef && (e.Flags&EfSelf == 0 || e.Flags&EfMove != 0)
}

// calleeLabel names a call's callee as written, or nothing when it is not a name.
func (c *checker) calleeLabel(call syntax.NodeID) string {
	var callee syntax.NodeID
	switch v := c.t.View(call); v.Kind() {
	case syntax.CallExpr:
		callee = v.AsCall().Callee().ID()
	case syntax.WsCallExpr:
		callee = v.AsWsCall().Callee().ID()
	}
	switch v := c.t.View(c.t.Unparen(callee)); v.Kind() {
	case syntax.Ident, syntax.MemberExpr:
		return v.Tok().Text()
	}
	return ""
}

// InsertedBorrow reports the call a Copy argument's inserted borrow lasts for, and the callee as written.
func (r *Result) InsertedBorrow(file FileID, node syntax.NodeID) (syntax.NodeID, string, bool) {
	l, ok := r.insertedBorrows[lendSite{file, node}]
	return l.call, l.callee, ok
}

// CopiedArg is the temporary-copy borrow an argument lent in place had, for a body that keeps the copy instead.
func (r *Result) CopiedArg(file FileID, node syntax.NodeID) (CoStep, bool) {
	l, ok := r.insertedBorrows[lendSite{file, node}]
	return CoStep{CoBorrow, l.want}, ok
}

// isFuture reports a `Future[T]`, which may keep a borrow its call was given.
func (tt *TypeTable) isFuture(t TypeID) bool {
	n := tt.Node(t)
	return n.Kind == KNamed && n.Ent != 0 && n.Ent == tt.futureEnt
}
