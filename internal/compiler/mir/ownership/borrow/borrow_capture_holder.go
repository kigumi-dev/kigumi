package borrow

import (
	"fmt"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
)

func (c *borrowCheck) checkPayloadBorrows(in midir.Inst) {
	vi := c.p.R.Variant(in.Ent)
	owner := c.p.R.Entity(in.Ent).Parent
	for i, a := range in.Args {
		if _, ok := c.holders[a]; !ok {
			continue
		}
		c.reportCode(in.Node, a, "borrow-in-payload", payloadName(vi, i), c.p.R.Entity(owner).Name)
	}
}

// checkElementBorrows is checkPayloadBorrows for OpArray: an element has no
// declared name, so it names the array's own type instead.
func (c *borrowCheck) checkElementBorrows(in midir.Inst) {
	t := c.p.R.TypeString(c.f.Locals[in.Dst].Type)
	if lit, ok := c.literalText(in.Node); ok {
		t = lit
	}
	for i, a := range in.Args {
		if _, ok := c.holders[a]; !ok {
			continue
		}
		help := c.copiedElementHelp(a)
		if help == "" {
			c.reportCode(in.Node, a, "borrow-in-element", fmt.Sprintf("element %d", i), t)
			continue
		}
		code, _ := sem.CodeByName("borrow-in-element")
		c.reportHelped(in.Node, a, code.Num, sem.FillTemplate(code.Template, fmt.Sprintf("element %d", i), t)+"; "+code.Help, 0, "", help)
	}
}

// copiedElementHelp points a borrow binding of a Copy value put in an array at the copy a named element type takes;
// a borrow written as `&x` right there was meant to be one.
func (c *borrowCheck) copiedElementHelp(a midir.LocalID) string {
	tt := c.p.R.Types
	ref := c.f.Locals[a].Type
	if tt.Kind(ref) != sem.KRef || tt.RefMut(ref) || !c.p.R.IsCopy(tt.Node(ref).Elem) {
		return ""
	}
	if d := c.definition(a); d != nil && d.Op == midir.OpBorrow {
		return ""
	}
	elem := c.p.R.TypeString(tt.Node(ref).Elem)
	return "the element is a borrow of the Copy `" + elem + "`; an element type of `" + elem + "` (as in `Array.of[" + elem + "](..)`) copies the value in instead"
}

// checkHolderPayloads is checkHolderFields for a variant: only a payload
// declared as a borrow, or routing one through its own ['a], is skipped.
func (c *borrowCheck) checkHolderPayloads(in midir.Inst) {
	vi := c.p.R.Variant(in.Ent)
	if len(vi.Payload) != len(in.Args) {
		return
	}
	owner := c.p.R.Entity(in.Ent).Parent
	if c.p.R.Types.BorrowWrapper(owner) {
		return
	}
	for i, a := range in.Args {
		if !c.unownedRef(a) || c.declaredAsBorrow(vi.Payload[i]) {
			continue
		}
		c.reportCode(in.Node, a, "borrow-owned-payload", payloadName(vi, i), c.p.R.Entity(owner).Name)
	}
}

func payloadName(vi *sem.VariantInfo, i int) string {
	if i < len(vi.Names) && vi.Names[i] != "" {
		return "`" + vi.Names[i] + "`"
	}
	return fmt.Sprintf("payload %d", i)
}

// literalText is the source of the array literal at n, which the user wrote in place of the call MIR lowered it to.
func (c *borrowCheck) literalText(n syntax.NodeID) (string, bool) {
	if c.f.File == 0 || n == 0 {
		return "", false
	}
	return syntax.ArrayLiteralText(c.p.R.Tree(c.f.File), n)
}
