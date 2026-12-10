package verify

import (
	midir "kigumi/internal/compiler/mir/ir"
)

// wrappedScalarMut reports a scalar `&mut` read out of an Option, Result or tuple: the slot holds the borrow itself,
// which for a scalar is the cell of the place it borrows.
func (p *verifier) wrappedScalarMut(f *midir.Func, in midir.Inst) bool {
	if _, ok := p.R.ScalarRefElem(f.Locals[in.Dst].Type); !ok {
		return false
	}
	return p.R.Types.WrapsBorrow(f.Locals[in.Args[0]].Type)
}
