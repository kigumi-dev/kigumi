package llgen

import midir "kigumi/internal/compiler/mir/ir"

func constDependencyOrder(f *midir.Func) []midir.Inst {
	counts := make([]int, len(f.Locals))
	defs := make([]*midir.Inst, len(f.Locals))
	for _, param := range f.Params {
		counts[param]++
	}
	for _, block := range f.Blocks {
		for i := range block.Insts {
			in := &block.Insts[i]
			if in.Op.Yields() {
				counts[in.Dst]++
				defs[in.Dst] = in
			}
		}
	}
	seen := make([]bool, len(f.Locals))
	var order []midir.Inst
	var visit func(midir.LocalID)
	visit = func(id midir.LocalID) {
		if seen[id] || counts[id] != 1 || f.Locals[id].Cell || defs[id] == nil {
			return
		}
		seen[id] = true
		in := defs[id]
		switch in.Op {
		case midir.OpAlias, midir.OpMove, midir.OpCopy, midir.OpShare, midir.OpBoxDirect, midir.OpVariant:
			for _, arg := range in.Args {
				visit(arg)
			}
		}
		order = append(order, *in)
	}
	for _, block := range f.Blocks {
		for _, in := range block.Insts {
			if in.Op.Yields() {
				visit(in.Dst)
			}
		}
	}
	return order
}
