package plan

import (
	"slices"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// staleCopies lists the value copies read after a write into their source, which as aliases would see the later value.
func (w *shareFacts) staleCopies() map[midir.LocalID]bool {
	var out map[midir.LocalID]bool
	for b, blk := range w.blocks {
		for k, in := range blk.Insts {
			if !w.valueCopy(in) {
				continue
			}
			if w.writtenWhileHeld(in.Dst, Point{b, k}) {
				if out == nil {
					out = map[midir.LocalID]bool{}
				}
				out[in.Dst] = true
			}
		}
	}
	return out
}

func (w *shareFacts) valueCopy(in midir.Inst) bool {
	if in.Op != midir.OpCopy || in.Share || len(in.Args) != 1 || w.f.Locals[in.Dst].Ent != 0 || len(w.defs[in.Dst]) != 1 {
		return false
	}
	t := w.f.Locals[in.Dst].Type
	return w.p.R.Types.Kind(t) != sem.KRef && w.p.copyable(t) && w.writable(in.Dst)
}

func (w *shareFacts) writtenWhileHeld(dst midir.LocalID, at Point) bool {
	rs := w.rootsOf(dst)
	held := func(x Point) bool {
		for _, e := range w.takesEffect(x) {
			if w.reachable(at, []Point{e}) && w.liveness().after(dst, e.Block, e.Inst) {
				return true
			}
		}
		return false
	}
	if w.anyHeld(w.sites(&w.blindIdx, w.unfreshBlind()), at, dst, held) {
		return true
	}
	for _, r := range rs.refs {
		if r.own {
			if w.anyHeld(w.rootSites(w.own, w.ownIdx, r.l), at, dst, held) || w.anyHeld(w.rootSites(w.inner, w.innerIdx, r.l), at, dst, held) {
				return true
			}
			continue
		}
		s, exact := w.exactRoot(dst, r.l, at)
		if w.anyHeld(w.rootSites(w.inner, w.innerIdx, r.l), at, dst, func(x Point) bool { return held(x) && (!exact || w.touches(r.l, x, s)) }) {
			return true
		}
	}
	return rs.volatile && w.anyHeld(w.sites(&w.callIdx, w.callPoints()), at, dst, held)
}

// siteIndex lists the instructions of each block a set of points names, in order.
type siteIndex map[int][]int

func (w *shareFacts) sites(slot **siteIndex, ps []Point) siteIndex {
	if *slot == nil {
		idx := siteIndex{}
		for _, p := range ps {
			idx[p.Block] = append(idx[p.Block], p.Inst)
		}
		for _, insts := range idx {
			slices.Sort(insts)
		}
		*slot = &idx
	}
	return **slot
}

func (w *shareFacts) rootSites(src map[midir.LocalID][]Point, cache map[midir.LocalID]**siteIndex, r midir.LocalID) siteIndex {
	slot, ok := cache[r]
	if !ok {
		slot = new(*siteIndex)
		cache[r] = slot
	}
	return w.sites(slot, src[r])
}

// anyHeld asks held only of the points inside dst's live range, so a straight-line body costs what it holds, not what it writes.
func (w *shareFacts) anyHeld(idx siteIndex, at Point, dst midir.LocalID, held func(Point) bool) bool {
	lv := w.liveness()
	for b, insts := range idx {
		last, open, any := lv.span(dst, b)
		if !any {
			continue
		}
		from := 0
		if b == at.Block && !w.reachable(at, []Point{{b, 0}}) {
			from, _ = slices.BinarySearch(insts, at.Inst+1)
		}
		for _, k := range insts[from:] {
			if !open && k >= last {
				break
			}
			if held(Point{b, k}) {
				return true
			}
		}
	}
	return false
}

func (w *shareFacts) callPoints() []Point {
	var out []Point
	for b, blk := range w.blocks {
		for k, in := range blk.Insts {
			switch in.Op {
			case midir.OpCall, midir.OpCallValue, midir.OpCallC, midir.OpFutureNew, midir.OpAwait:
				out = append(out, Point{b, k})
			}
		}
	}
	return out
}

// A `&mut` borrow writes when a callee runs with it, not where it is made.
func (w *shareFacts) takesEffect(x Point) []Point {
	in := w.inst(x)
	if in.Op != midir.OpBorrow || in.Index != 1 {
		return []Point{x}
	}
	var calls []Point
	seen := map[midir.LocalID]bool{}
	var walk func(v midir.LocalID) bool
	walk = func(v midir.LocalID) bool {
		if seen[v] {
			return true
		}
		seen[v] = true
		for _, u := range w.uses[v] {
			use := w.inst(u.at)
			switch {
			case u.term:
				return false
			case use.Op == midir.OpDrop || use.Op == midir.OpRelease:
			case use.Op == midir.OpCall || use.Op == midir.OpCallValue:
				calls = append(calls, u.at)
			case use.Op == midir.OpNewCell || use.Op == midir.OpAlias || use.Op == midir.OpCopy || use.Op == midir.OpMove:
				if !walk(use.Dst) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	if !walk(in.Dst) || len(calls) == 0 {
		return []Point{x}
	}
	return calls
}

// A write into a value this body just built cannot reach what another local holds, so it is not a blind write.
func (w *shareFacts) unfreshBlind() []Point {
	if w.blindKept == nil {
		w.blindKept = []Point{}
		for _, at := range w.blind {
			if in := w.inst(at); (in.Op != midir.OpSetField && in.Op != midir.OpSetIndex) || !w.freshBase(in.Args[0]) {
				w.blindKept = append(w.blindKept, at)
			}
		}
	}
	return w.blindKept
}

func (w *shareFacts) freshBase(v midir.LocalID) bool {
	if w.f.Locals[v].Ent != 0 || len(w.defs[v]) != 1 {
		return false
	}
	d := *w.defs[v][0]
	return d.Op == midir.OpRecord || d.Op == midir.OpArray || d.Op == midir.OpVariant || mir.FixedFill(d)
}
