package sem

import (
	"strings"

	"kigumi/internal/compiler/syntax"
)

type leaseWalk struct {
	c        *checker
	fn       string
	captured map[EntityID]bool
	tainted  map[EntityID]bool
}

func (w *leaseWalk) walk(n syntax.NodeID) {
	t := w.c.t
	switch t.Kind(n) {
	case syntax.CallExpr, syntax.WsCallExpr:
		w.call(n)
	case syntax.AssignStmt:
		a := t.View(n).AsAssign()
		w.store(n, a.Target().ID(), a.Value().ID())
	case syntax.ForExpr:
		loop := forExpr(t, n)
		if loop.Pattern != 0 {
			if w.mentions(loop.Head) {
				w.taintDefs(loop.Pattern)
			}
			if _, ok := w.capturedRoot(loop.Head); ok {
				w.captureSharedDefs(loop.Pattern)
			}
		}
	case syntax.MatchExpr:
		scrutinee := t.View(n).AsMatch().Scrutinee().ID()
		if w.mentions(scrutinee) {
			for arm := range t.View(n).AsMatch().Arms().IDs() {
				w.taintDefs(matchArm(t, arm).Pattern)
			}
		}
		if _, ok := w.capturedRoot(scrutinee); ok {
			for arm := range t.View(n).AsMatch().Arms().IDs() {
				w.captureSharedDefs(matchArm(t, arm).Pattern)
			}
		}
	case syntax.IfLetExpr:
		if s := ifLet(t, n); w.mentions(s.Init) {
			w.taintDefs(s.Pattern)
		}
		if s := ifLet(t, n); s.Init != 0 {
			if _, ok := w.capturedRoot(s.Init); ok {
				w.captureSharedDefs(s.Pattern)
			}
		}
	case syntax.LetStmt:
		let := t.View(n).AsLet()
		if _, ok := w.capturedRoot(let.Init().ID()); ok && w.sharedStorage(w.c.info.Types[let.Init().ID()], map[TypeID]bool{}) {
			w.captureDefs(let.Pattern().ID())
		}
		if init := t.View(n).AsLet().Init().ID(); init != 0 && w.mentions(init) {
			w.taintDefs(t.View(n).AsLet().Pattern().ID())
		}
	}
	for child := range t.View(n).Children() {
		w.walk(child.ID())
	}
}

func (w *leaseWalk) call(n syntax.NodeID) {
	t := w.c.t
	var args []syntax.NodeID
	var callee syntax.NodeID
	if t.Kind(n) == syntax.CallExpr {
		v := t.View(n).AsCall()
		callee, args = v.Callee().ID(), v.Args().AppendIDs(nil)
	} else {
		v := t.View(n).AsWsCall()
		callee, args = v.Callee().ID(), v.Args().AppendIDs(nil)
	}
	// Parentheses change no dispatch, so `(saved.push)(p)` carries what `saved.push(p)` does.
	callee = t.Unparen(callee)
	if t.Kind(callee) == syntax.MemberExpr {
		if _, ok := w.capturedPlace(t.View(callee).AsMember().Base().ID()); ok {
			call := w.c.info.Calls[n]
			if call.Callee != 0 && nonEscapingIntrinsics[w.c.r.intrinsicKey(call.Callee, w.c.r.Fn(call.Callee))] {
				for _, a := range args {
					w.captureCallback(t.View(a).ArgValue().ID())
				}
			}
		}
	}
	carries := false
	if t.Kind(callee) == syntax.MemberExpr {
		carries = w.mentions(t.View(callee).AsMember().Base().ID())
	}
	feeds := carries
	for _, a := range args {
		carries = carries || w.mentions(a)
		v := t.View(a).ArgValue().ID()
		if !w.callable(v) {
			feeds = feeds || w.mentions(v)
		}
	}
	if !carries {
		return
	}
	if feeds {
		if t.Kind(callee) == syntax.Lambda {
			w.taintCallback(callee)
		}
		for _, a := range args {
			w.taintCallback(t.View(a).ArgValue().ID())
		}
	}
	if t.Kind(callee) == syntax.MemberExpr {
		base := t.View(callee).AsMember().Base().ID()
		if name, ok := w.capturedPlace(base); ok {
			w.c.errAt(n, cLeaseStored, w.fn, name)
			return
		}
		if ent := w.rootEnt(base); ent != 0 {
			w.tainted[ent] = true
		}
	}
	for _, a := range args {
		v := t.View(a).ArgValue().ID()
		if t.Kind(v) == syntax.BorrowExpr && t.View(v).AsBorrow().Flags()&syntax.FlagMut != 0 {
			if name, ok := w.capturedPlace(t.View(v).AsBorrow().Operand().ID()); ok {
				w.c.errAt(n, cLeaseStored, w.fn, name)
				return
			}
		}
	}
	if name, ok := w.retainingCallee(callee); ok {
		w.c.errAt(n, cLeasePassed, w.fn, name)
	}
}

func (w *leaseWalk) retainingCallee(callee syntax.NodeID) (string, bool) {
	ent := w.c.info.Uses[callee]
	if ent == 0 {
		return "this function value", w.c.t.Kind(callee) != syntax.Lambda && w.callable(callee)
	}
	e := &w.c.r.Entities[ent]
	switch e.Kind {
	case EntFn:
		path := w.c.r.Packages[e.Pkg].Path
		if path == "std" || strings.HasPrefix(path, "std/") {
			return "", false
		}
		if w.c.r.Fn(ent).Body == 0 {
			return "", false
		}
		return e.Name, true
	case EntClosure, EntLocal, EntParam, EntField, EntFieldParam:
		return e.Name, true
	}
	return "", false
}

func (w *leaseWalk) store(n, target, value syntax.NodeID) {
	if !w.mentions(value) {
		return
	}
	if name, ok := w.capturedPlace(target); ok {
		w.c.errAt(n, cLeaseStored, w.fn, name)
		return
	}
	if ent := w.rootEnt(target); ent != 0 {
		w.tainted[ent] = true
	}
}

func (w *leaseWalk) taintDefs(n syntax.NodeID) {
	if ent := w.c.info.Defs[n]; ent != 0 {
		w.tainted[ent] = true
	}
	for child := range w.c.t.View(n).Children() {
		w.taintDefs(child.ID())
	}
}

func (w *leaseWalk) mentions(n syntax.NodeID) bool {
	if w.tainted[w.c.info.Uses[n]] {
		return true
	}
	found := false
	for child := range w.c.t.View(n).Children() {
		if w.mentions(child.ID()) {
			found = true
			break
		}
	}
	return found && w.canCarry(n)
}

func (w *leaseWalk) canCarry(n syntax.NodeID) bool {
	ty := w.c.info.Types[n]
	if ty == 0 {
		return true
	}
	return w.c.r.leaseCarrier(ty) || len(w.c.r.leaseInterfaces(ty)) > 0
}

func (w *leaseWalk) rootEnt(n syntax.NodeID) EntityID {
	for n != 0 {
		if ent := w.c.info.Uses[n]; ent != 0 && w.c.t.Kind(n) != syntax.MemberExpr {
			return ent
		}
		next := syntax.NodeID(0)
		for child := range w.c.t.View(n).Children() {
			next = child.ID()
			break
		}
		n = next
	}
	return 0
}

func (w *leaseWalk) capturedPlace(n syntax.NodeID) (string, bool) {
	n = w.c.t.Unparen(n)
	switch w.c.t.Kind(n) {
	case syntax.IfExpr, syntax.IfLetExpr, syntax.MatchExpr, syntax.Block,
		syntax.RecordLit, syntax.TupleLit, syntax.UnsafeExpr, syntax.ContextExpr,
		syntax.AllocatorExpr, syntax.ComptimeExpr, syntax.CallExpr, syntax.WsCallExpr,
		syntax.BracketExpr:
		return w.capturedValue(n)
	}
	return w.capturedPlaceShallow(n)
}

func (w *leaseWalk) capturedPlaceShallow(n syntax.NodeID) (string, bool) {
	ent := w.rootEnt(n)
	if ent == 0 {
		return "", false
	}
	e := &w.c.r.Entities[ent]
	return e.Name, w.captured[ent] || e.Kind == EntStatic
}

func (w *leaseWalk) capturedRoot(n syntax.NodeID) (string, bool) {
	return w.capturedValue(n)
}

func (w *leaseWalk) capturedValue(n syntax.NodeID) (string, bool) {
	if n == 0 {
		return "", false
	}
	t := w.c.t
	n = t.Unparen(n)
	switch t.Kind(n) {
	case syntax.Block:
		return w.blockAlias(t.View(n).AsBlock())
	case syntax.IfExpr:
		v := t.View(n).AsIf()
		if name, ok := w.blockAlias(v.Then()); ok {
			return name, true
		}
		if v.Else().ID() != 0 {
			return w.capturedValue(v.Else().ID())
		}
		return "", false
	case syntax.IfLetExpr:
		s := ifLet(t, n)
		if _, ok := w.capturedValue(s.Init); ok {
			w.captureSharedDefs(s.Pattern)
		}
		if name, ok := w.blockAlias(t.View(n).AsIfLet().Then()); ok {
			return name, true
		}
		if s.Else != 0 {
			return w.capturedValue(s.Else)
		}
		return "", false
	case syntax.MatchExpr:
		m := t.View(n).AsMatch()
		if _, ok := w.capturedValue(m.Scrutinee().ID()); ok {
			for arm := range m.Arms().IDs() {
				w.captureSharedDefs(matchArm(t, arm).Pattern)
			}
		}
		for arm := range m.Arms().IDs() {
			if name, ok := w.capturedValue(matchArm(t, arm).Body); ok {
				return name, true
			}
		}
		return "", false
	case syntax.RecordLit:
		for field := range t.View(n).AsRecordLit().Fields().IDs() {
			switch t.Kind(field) {
			case syntax.FieldInit:
				if name, ok := w.capturedValue(t.View(field).AsFieldInit().Value().ID()); ok {
					return name, true
				}
			case syntax.Spread:
				if name, ok := w.capturedValue(t.View(field).AsSpread().Value().ID()); ok {
					return name, true
				}
			}
		}
		return "", false
	case syntax.TupleLit:
		for elem := range t.List(n).IDs() {
			if name, ok := w.capturedValue(elem); ok {
				return name, true
			}
		}
		return "", false
	case syntax.UnsafeExpr:
		return w.blockAlias(t.View(n).AsUnsafe().Body())
	case syntax.ContextExpr:
		return w.blockAlias(t.View(n).AsContext().Body())
	case syntax.AllocatorExpr:
		return w.blockAlias(t.View(n).AsAllocator().Body())
	case syntax.ComptimeExpr:
		return w.capturedValue(t.View(n).AsComptime().Body().ID())
	case syntax.MoveExpr:
		return w.capturedValue(t.View(n).AsMove().Operand().ID())
	case syntax.BorrowExpr:
		return w.capturedValue(t.View(n).AsBorrow().Operand().ID())
	case syntax.DerefExpr:
		return w.capturedValue(t.View(n).AsDeref().Operand().ID())
	case syntax.TryExpr:
		return w.capturedValue(t.View(n).AsTry().Operand().ID())
	case syntax.CallExpr, syntax.WsCallExpr:
		return w.capturedCall(n)
	case syntax.BracketExpr:
		if w.c.info.Calls[n].Kind == CallIndex {
			return w.capturedValue(t.View(n).AsBracket().Base().ID())
		}
	case syntax.Lambda,
		syntax.IntLit, syntax.FloatLit, syntax.CharLit, syntax.BoolLit,
		syntax.StringLit, syntax.ByteStringLit, syntax.ShellLit, syntax.UnitLit:
		return "", false
	}
	return w.capturedPlaceShallow(n)
}

func (w *leaseWalk) blockAlias(b syntax.BlockView) (string, bool) {
	tail := b.Tail()
	if !tail.Valid() {
		return "", false
	}
	return w.capturedValue(tail.ID())
}
