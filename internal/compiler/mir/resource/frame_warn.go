package resource

import (
	"fmt"
	"slices"

	midir "kigumi/internal/compiler/mir/ir"
	mirlayout "kigumi/internal/compiler/mir/layout"
	"kigumi/internal/compiler/sem"
)

// Past this a frame crowds the 8 MiB stack a thread usually gets.
const largeFrameLimit = 1 << 20

// A freestanding stack is typically tens of KiB.
const unguardedFrameLimit = 64 << 10

func (c *budgetCheck) warnLargeFrames(bodies map[sem.EntityID]*midir.Func, unguarded bool) {
	limit, code := uint64(largeFrameLimit), "large-stack-frame"
	if unguarded {
		limit, code = unguardedFrameLimit, "large-stack-frame-unguarded"
	}
	ents := make([]sem.EntityID, 0, len(bodies))
	for ent := range bodies {
		ents = append(ents, ent)
	}
	slices.Sort(ents)
	for _, ent := range ents {
		f := bodies[ent]
		if f == nil {
			continue
		}
		if p := c.r.Packages[c.r.Entity(ent).Pkg]; p.Std || p.Module != "" {
			continue
		}
		if n := stackLocalBytes(c.r, f); n > limit {
			c.emitResourceDiag(f, code, c.r.Entity(ent).Name, fmt.Sprint(n), fmt.Sprint(limit))
		}
	}
}

// stackLocalBytes sums the inline locals on the machine stack at layout size; a rename shares its source's slot.
func stackLocalBytes(r *sem.Result, f *midir.Func) uint64 {
	rename := renames(f)
	var total uint64
	for i, l := range f.Locals {
		id := midir.LocalID(i)
		if !f.IsDirect(id) || rename[id] || f.Async && f.Slot[i] >= 0 {
			continue
		}
		size, _ := mirlayout.AggLayout(r, l.Type)
		total += uint64(size)
	}
	return total
}

func renames(f *midir.Func) map[midir.LocalID]bool {
	out := map[midir.LocalID]bool{}
	for _, blk := range f.Blocks {
		for _, in := range blk.Insts {
			if in.Op == midir.OpAlias || in.Op == midir.OpMove {
				out[in.Dst] = true
			}
		}
	}
	return out
}
