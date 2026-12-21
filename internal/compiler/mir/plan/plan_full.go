package plan

import (
	"slices"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// lateReleases are resource temporaries released at their full expression's
// end; planFunc orders the merged release point newest created first.
type lateReleases map[Point][]midir.LocalID

// releasedLate leaves out a temporary its last use hands to a callee or a
// closure by value: the drop goes with it, even where the callee only lends.
func (p *planner) releasedLate(f *midir.Func, t midir.LocalID, u use) bool {
	if !p.R.HoldsResource(f.Locals[t].Type) {
		return false
	}
	insts := f.Blocks[u.block].Insts
	return u.inst >= len(insts) || !p.passedByValue(f, insts[u.inst], t)
}

func (p *planner) passedByValue(f *midir.Func, in midir.Inst, t midir.LocalID) bool {
	switch in.Op {
	case midir.OpClosure, midir.OpBind, midir.OpFutureNew, midir.OpCallC:
		return slices.Contains(in.Args, t)
	case midir.OpCall, midir.OpCallValue:
	default:
		return false
	}
	for i, a := range in.Args {
		if a != t || in.Op == midir.OpCallValue && i == 0 || p.lentReceiver(in, i) || p.LentByType(f, &in, i) {
			continue
		}
		if pt, ok := p.DeclaredParam(in, i); ok && p.R.Types.Kind(pt) == sem.KRef {
			continue
		}
		return true
	}
	return false
}

func (p *planner) lentReceiver(in midir.Inst, i int) bool {
	at := 0
	if in.Op == midir.OpCallValue {
		at = 1
	}
	if i != at || in.Ent == 0 || p.R.Entity(in.Ent).Kind != sem.EntFn {
		return false
	}
	recv := p.R.Fn(in.Ent).Recv
	return recv == sem.RecvSelf || recv == sem.RecvMut
}

func (l lateReleases) add(f *midir.Func, t midir.LocalID, u use) {
	at := Point{u.block, fullEnd(f, f.Locals[t].FullExpr, u.block, u.inst)}
	l[at] = append(l[at], t)
}

func (l lateReleases) into(plan map[Point][]midir.LocalID) {
	for at, ts := range l {
		plan[at] = append(plan[at], ts...)
	}
}

// fullEnd stops at an await: the async frame saves only what is read after it.
func fullEnd(f *midir.Func, fx int32, b, k int) int {
	if fx == 0 {
		return k
	}
	insts := f.Blocks[b].Insts
	for i := k + 1; i < len(insts); i++ {
		switch {
		case insts[i].Op == midir.OpAwait:
			return k
		case insts[i].FullEnd == fx:
			return i
		}
	}
	return k
}

func collectFullEnds(f *midir.Func) map[int32][]Point {
	out := map[int32][]Point{}
	for b, blk := range f.Blocks {
		for i, in := range blk.Insts {
			if in.FullEnd != 0 {
				out[in.FullEnd] = append(out[in.FullEnd], Point{b, i})
			}
		}
	}
	return out
}

// placeLate releases t after each full-expression end reachable with t defined; structural exits are marked as ends too.
func (p *planner) placeLate(f *midir.Func, t midir.LocalID, plan map[Point][]midir.LocalID, fullEnds map[int32][]Point, isTemp func(midir.LocalID) bool, defBlocks map[int]bool, flow **flowGraph) bool {
	points := fullEnds[f.Locals[t].FullExpr]
	if len(points) == 0 {
		return false
	}
	if *flow == nil {
		*flow = newFlowGraph(f)
	}
	g := *flow
	if f.Async && awaitBeforeMarker(f, g, defBlocks, points) {
		return false
	}
	in, reach := mustDefinedBlocks(f, g, t, isTemp)
	any := false
	for _, pt := range points {
		if !reach[pt.Block] || !definedAt(f, t, isTemp, in, pt) || readsAfter(f, g, t, pt, isTemp) {
			continue
		}
		if !slices.Contains(plan[pt], t) {
			plan[pt] = append(plan[pt], t)
		}
		any = true
	}
	return any
}

// readsAfter reports a read of t reachable after pt without t defined again; a marker before an outer expression's read cannot end t.
func readsAfter(f *midir.Func, g *flowGraph, t midir.LocalID, pt Point, isTemp func(midir.LocalID) bool) bool {
	type at struct{ block, start int }
	seen := map[at]bool{}
	queue := []at{{pt.Block, pt.Inst + 1}}
	for len(queue) > 0 {
		cur := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		blk := f.Blocks[cur.block]
		start := min(cur.start, len(blk.Insts))
		redefined := false
		for i := start; i < len(blk.Insts); i++ {
			in := blk.Insts[i]
			if slices.Contains(in.Args, t) {
				return true
			}
			if definesTemp(in, isTemp) && in.Dst == t {
				redefined = true
				break
			}
		}
		if redefined {
			continue
		}
		if slices.Contains(blk.Term.Args, t) {
			return true
		}
		for _, next := range g.succ(cur.block) {
			queue = append(queue, at{int(next), 0})
		}
	}
	return false
}

// awaitBeforeMarker is conservative: an async frame keeps only locals read after an await, so a crossed await keeps the old placement.
func awaitBeforeMarker(f *midir.Func, g *flowGraph, defBlocks map[int]bool, points []Point) bool {
	seen := make([]bool, len(f.Blocks))
	var forward []int
	for b := range defBlocks {
		if !seen[b] {
			seen[b] = true
			forward = append(forward, b)
		}
	}
	for len(forward) > 0 {
		b := forward[len(forward)-1]
		forward = forward[:len(forward)-1]
		for _, next := range g.succ(b) {
			if !seen[next] {
				seen[next] = true
				forward = append(forward, int(next))
			}
		}
	}
	for _, pt := range points {
		between := make([]bool, len(f.Blocks))
		stack := []int{pt.Block}
		between[pt.Block] = true
		for len(stack) > 0 {
			b := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, pr := range g.preds[b] {
				if !between[pr] {
					between[pr] = true
					stack = append(stack, pr)
				}
			}
		}
		for b, has := range seen {
			if !has || !between[b] {
				continue
			}
			insts := f.Blocks[b].Insts
			if b == pt.Block {
				insts = insts[:min(pt.Inst, len(insts))]
			}
			for _, in := range insts {
				if in.Op == midir.OpAwait {
					return true
				}
			}
		}
	}
	return false
}

// mustDefinedBlocks computes, per block, whether t is defined on every path into it and whether the block is reachable from entry.
func mustDefinedBlocks(f *midir.Func, g *flowGraph, t midir.LocalID, isTemp func(midir.LocalID) bool) (in []bool, reach []bool) {
	n := len(f.Blocks)
	def := make([]bool, n)
	for b, blk := range f.Blocks {
		for _, inst := range blk.Insts {
			if definesTemp(inst, isTemp) && inst.Dst == t {
				def[b] = true
				break
			}
		}
	}
	reach = make([]bool, n)
	if n == 0 {
		return nil, reach
	}
	reach[0] = true
	queue := []int{0}
	for len(queue) > 0 {
		b := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, next := range g.succ(b) {
			if !reach[next] {
				reach[next] = true
				queue = append(queue, int(next))
			}
		}
	}
	in = make([]bool, n)
	for b := range in {
		in[b] = true
	}
	in[0] = false
	for changed := true; changed; {
		changed = false
		for b := range n {
			if !reach[b] || b == 0 {
				continue
			}
			v, preds := true, 0
			for _, pr := range g.preds[b] {
				if !reach[pr] {
					continue
				}
				preds++
				if !(in[pr] || def[pr]) {
					v = false
				}
			}
			if preds == 0 {
				v = false
			}
			if v != in[b] {
				in[b], changed = v, true
			}
		}
	}
	return in, reach
}

func definedAt(f *midir.Func, t midir.LocalID, isTemp func(midir.LocalID) bool, in []bool, pt Point) bool {
	defined := in[pt.Block]
	blk := f.Blocks[pt.Block]
	for i := range min(pt.Inst+1, len(blk.Insts)) {
		if in := blk.Insts[i]; definesTemp(in, isTemp) && in.Dst == t {
			defined = true
		}
	}
	return defined
}
