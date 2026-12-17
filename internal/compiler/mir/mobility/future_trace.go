package mobility

import (
	"cmp"
	"maps"
	"slices"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

type futureSource struct {
	kind uint8
	ent  sem.EntityID
}

const (
	futureUnknown uint8 = iota
	futureItem
	futureBody
	futureUnpinned
)

type futureFact map[futureSource]bool
type futureTrace map[midir.LocalID]futureFact

var unknownFuture = futureFact{{kind: futureUnknown}: true}

func (t futureTrace) fact(l midir.LocalID) futureFact {
	if t[l] == nil {
		return unknownFuture
	}
	return t[l]
}

func (t futureTrace) note(in midir.Inst, unpinned func(sem.EntityID) bool) {
	if !in.Op.Yields() {
		return
	}
	var value futureFact
	switch in.Op {
	case midir.OpFnItem:
		value = futureFact{{kind: futureItem, ent: in.Ent}: true}
	case midir.OpFutureNew:
		if len(in.Args) > 0 {
			value = futureFact{}
			for source := range t.fact(in.Args[0]) {
				if source.kind == futureItem {
					value[futureSource{kind: futureBody, ent: source.ent}] = true
				} else {
					value[futureSource{kind: futureUnknown}] = true
				}
			}
		}
	case midir.OpAlias, midir.OpShare, midir.OpMove, midir.OpCopy:
		if len(in.Args) == 1 {
			value = t[in.Args[0]]
		}
	case midir.OpCall:
		if unpinned != nil && unpinned(in.Ent) {
			value = futureFact{{kind: futureUnpinned}: true}
		}
	}
	if value == nil {
		delete(t, in.Dst)
	} else {
		t[in.Dst] = value
	}
}

func (t futureTrace) clone() futureTrace {
	if t == nil {
		return nil
	}
	return maps.Clone(t)
}

func futureBlockInputs(f *midir.Func, unpinned func(sem.EntityID) bool) []futureTrace {
	inputs := make([]futureTrace, len(f.Blocks))
	if len(inputs) == 0 {
		return inputs
	}
	live := futureLiveInputs(f)
	inputs[0] = futureTrace{}
	work := []midir.BlockID{0}
	queued := make([]bool, len(inputs))
	queued[0] = true
	for len(work) > 0 {
		b := work[0]
		work = work[1:]
		queued[b] = false
		out := inputs[b].clone()
		for _, in := range f.Blocks[b].Insts {
			out.note(in, unpinned)
		}
		for _, next := range f.Blocks[b].Term.Targets {
			changed := false
			if inputs[next] == nil {
				inputs[next], changed = futureTrace{}, true
				for l := range live[next] {
					if fact := out[l]; fact != nil {
						inputs[next][l] = fact
					}
				}
			} else {
				for l := range live[next] {
					previous := inputs[next].fact(l)
					var merged futureFact
					for source := range out.fact(l) {
						if !previous[source] {
							if merged == nil {
								merged = maps.Clone(previous)
							}
							merged[source] = true
						}
					}
					if merged != nil {
						inputs[next][l], changed = merged, true
					}
				}
			}
			if changed && !queued[next] {
				queued[next] = true
				work = append(work, next)
			}
		}
	}
	return inputs
}

func (f futureFact) sources() []futureSource {
	return slices.SortedFunc(maps.Keys(f), func(a, b futureSource) int {
		if n := cmp.Compare(a.kind, b.kind); n != 0 {
			return n
		}
		return cmp.Compare(a.ent, b.ent)
	})
}
