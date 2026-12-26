package borrow

import midir "kigumi/internal/compiler/mir/ir"

// taskVia is a borrow (slot bit, nslot for the frame) a body's check leaves to owner's: reported here unless the owner
// reports it, or, when reported is false, never reported here.
type taskVia struct {
	bit      int
	owner    taskOwner
	reported bool
}

type ownKey struct {
	g    *midir.Func
	slot int
}

// owners is what r's check reports of the borrows it sees escaping and what it leaves to callees, as checkTaskJoins
// decides it.
func (r *taskRun) owners() (srcSet, []taskVia) {
	keep := r.reportable()
	var owned srcSet
	var via []taskVia
	mark := func(bits srcSet, o taskOwner, reported bool) {
		bits.and(keep).each(func(b int) {
			if o.ent == 0 {
				owned = owned.with(b - r.nslot)
				return
			}
			via = append(via, taskVia{bit: b - r.nslot, owner: o, reported: reported})
		})
	}
	for i := range r.srcs {
		if s := r.self() + 1 + i; r.lost(s) {
			mark(r.within(s), taskOwner{}, true)
		}
	}
	for _, ev := range r.events {
		if ev.bound {
			mark(srcSet{}.with(r.self()), ev.owner, true)
			continue
		}
		mark(r.reach(ev.bits), ev.owner, true)
	}
	for _, ev := range r.handed {
		mark(ev.bits, ev.owner, false)
	}
	return owned, via
}

// ownerReports reports whether o's own check, or one it leaves the borrow to in turn, reports o's borrow escaping. A
// chain counts only when it ends in a report, so two bodies never leave a borrow to each other.
func (c *borrowCheck) ownerReports(o taskOwner) bool {
	memo := c.state.taskOwners
	if memo == nil {
		memo = map[ownKey]bool{}
		c.state.taskOwners = memo
	}
	seen := map[ownKey]bool{}
	var visit func(o taskOwner) bool
	visit = func(o taskOwner) bool {
		e := o.ent
		if m := c.methodOf(e); m != 0 {
			e = m
		}
		g := c.p.ByEnt[e]
		if g == nil {
			return false
		}
		k := ownKey{g, o.slot}
		if v, ok := memo[k]; ok {
			return v
		}
		if seen[k] {
			return false
		}
		seen[k] = true
		f := c.taskFateOf(o.ent, nil)
		bit := o.slot
		if bit < 0 {
			bit = f.nslot
		}
		found := f.owned.has(bit)
		for _, v := range f.via {
			if !found && v.bit == bit && (v.reported && !c.mayReport(v.owner) || visit(v.owner)) {
				found = true
			}
		}
		if found {
			memo[k] = true
		}
		return found
	}
	if visit(o) {
		return true
	}
	for k := range seen {
		memo[k] = false
	}
	return false
}

// mayReport is whether o's own summary has the borrow escape at all; without it, its check cannot report it.
func (c *borrowCheck) mayReport(o taskOwner) bool {
	f := c.taskFateOf(o.ent, nil)
	if o.slot < 0 {
		return f.escapeSelf
	}
	return f.escapes.has(o.slot)
}
