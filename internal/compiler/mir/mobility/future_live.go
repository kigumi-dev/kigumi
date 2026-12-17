package mobility

import (
	"maps"

	mirflow "kigumi/internal/compiler/mir/flow"
	midir "kigumi/internal/compiler/mir/ir"
	opdef "kigumi/internal/compiler/mir/ops"
)

func futureLiveInputs(f *midir.Func) []map[midir.LocalID]bool {
	inputs := make([]map[midir.LocalID]bool, len(f.Blocks))
	handoff, hasHandoff := opdef.StdOpIdOf("TASK_HANDOFF")
	order := mirflow.BackwardOrder(f)
	for changed := true; changed; {
		changed = false
		for _, b := range order {
			blk := &f.Blocks[b]
			live := map[midir.LocalID]bool{}
			for _, next := range blk.Term.Targets {
				maps.Copy(live, inputs[next])
			}
			for i := len(blk.Insts) - 1; i >= 0; i-- {
				in := blk.Insts[i]
				if in.Op.Yields() {
					needed := live[in.Dst]
					delete(live, in.Dst)
					if needed {
						switch in.Op {
						case midir.OpAlias, midir.OpShare, midir.OpMove, midir.OpCopy:
							if len(in.Args) == 1 {
								live[in.Args[0]] = true
							}
						case midir.OpFutureNew:
							if len(in.Args) > 0 {
								live[in.Args[0]] = true
							}
						}
					}
				}
				if in.Op == midir.OpAwait && len(in.Args) == 1 {
					live[in.Args[0]] = true
				}
				if id, ok := in.StdOp(); ok && hasHandoff && id == handoff && len(in.Args) >= 2 {
					live[in.Args[1]] = true
				}
			}
			if !maps.Equal(inputs[b], live) {
				inputs[b], changed = live, true
			}
		}
	}
	return inputs
}
