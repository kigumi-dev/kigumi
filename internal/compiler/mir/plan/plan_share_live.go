package plan

import (
	"slices"

	midir "kigumi/internal/compiler/mir/ir"
)

// A drop, a move or a new definition ends a local's value; a release reads nothing.
type liveness struct {
	blocks []midir.Block
	n      int
	out    [][]uint64
	events []map[midir.LocalID][]liveEvent
}

func newLiveness(blocks []midir.Block, n int) *liveness {
	words := (n + 63) / 64
	lv := &liveness{blocks: blocks, n: n, out: make([][]uint64, len(blocks))}
	in := make([][]uint64, len(blocks))
	for b := range blocks {
		lv.out[b], in[b] = make([]uint64, words), make([]uint64, words)
	}
	for changed := true; changed; {
		changed = false
		for b := len(blocks) - 1; b >= 0; b-- {
			for _, s := range blocks[b].Term.Targets {
				for i, x := range in[s] {
					lv.out[b][i] |= x
				}
			}
			live := append([]uint64(nil), lv.out[b]...)
			lv.blockIn(midir.BlockID(b), live)
			for i := range live {
				if live[i] != in[b][i] {
					in[b], changed = live, true
					break
				}
			}
		}
	}
	return lv
}

func (lv *liveness) blockIn(b midir.BlockID, live []uint64) {
	blk := &lv.blocks[b]
	for _, a := range blk.Term.Args {
		live[a/64] |= 1 << (a % 64)
	}
	for k := len(blk.Insts) - 1; k >= 0; k-- {
		in := &blk.Insts[k]
		for _, l := range ends(*in) {
			live[l/64] &^= 1 << (l % 64)
		}
		if reads(in.Op) {
			for _, a := range in.Args {
				live[a/64] |= 1 << (a % 64)
			}
		}
	}
}

func reads(op midir.Opcode) bool { return op != midir.OpDrop && op != midir.OpRelease }

func ends(in midir.Inst) []midir.LocalID {
	var out []midir.LocalID
	if in.Op.Yields() {
		out = append(out, in.Dst)
	}
	switch in.Op {
	case midir.OpDrop, midir.OpRelease, midir.OpMove:
		out = append(out, in.Args...)
	}
	return out
}

type liveEvent struct {
	at   int
	read bool
}

// after answers by the first read or end of l past k; the events of a block are listed once, in order.
func (lv *liveness) after(l midir.LocalID, b, k int) bool {
	if int(l) >= lv.n {
		return false
	}
	if lv.events == nil {
		lv.events = make([]map[midir.LocalID][]liveEvent, len(lv.blocks))
	}
	if lv.events[b] == nil {
		lv.events[b] = lv.listEvents(b)
	}
	evs := lv.events[b][l]
	i, _ := slices.BinarySearchFunc(evs, k, func(e liveEvent, k int) int { return e.at - k - 1 })
	if i < len(evs) {
		return evs[i].read
	}
	blk := &lv.blocks[b]
	if slices.Contains(blk.Term.Args, l) {
		return true
	}
	return lv.out[b][l/64]&(1<<(l%64)) != 0
}

func (lv *liveness) listEvents(b int) map[midir.LocalID][]liveEvent {
	out := map[midir.LocalID][]liveEvent{}
	for j, in := range lv.blocks[b].Insts {
		read := map[midir.LocalID]bool{}
		if reads(in.Op) {
			for _, a := range in.Args {
				if !read[a] {
					read[a] = true
					out[a] = append(out[a], liveEvent{j, true})
				}
			}
		}
		for _, e := range ends(in) {
			if !read[e] {
				read[e] = true
				out[e] = append(out[e], liveEvent{j, false})
			}
		}
	}
	return out
}

// span is where l is touched in block b: its last event, whether it stays live past the block's end, and whether it appears at all.
func (lv *liveness) span(l midir.LocalID, b int) (last int, open, any bool) {
	if int(l) >= lv.n {
		return 0, false, false
	}
	lv.after(l, b, -1)
	evs := lv.events[b][l]
	open = slices.Contains(lv.blocks[b].Term.Args, l) || lv.out[b][l/64]&(1<<(l%64)) != 0
	if len(evs) > 0 {
		last = evs[len(evs)-1].at
	}
	return last, open, len(evs) > 0 || open
}
