package sem

import (
	"kigumi/internal/compiler/sem/asmtable"
	"kigumi/internal/compiler/syntax"
)

// Output types for out/inout/lateout operands are settled later, by asmResult.
func (c *checker) asmOperand(line syntax.NodeID, arch *asmtable.Architecture, labels map[string]syntax.NodeID) AsmOperand {
	o := c.t.View(line).AsAsmOperand()
	op := AsmOperand{Field: -1, Expr: o.Expr().ID(), Node: line}
	if o.Label().Valid() {
		op.Label = o.Label().Text()
		if _, dup := labels[op.Label]; dup {
			c.errAt(line, cAsmLabelDup, op.Label)
		}
		labels[op.Label] = line
	}
	switch kind := o.Dir().Text(); kind {
	case "in":
		op.Kind = AsmIn
	case "out":
		op.Kind = AsmOut
	case "inout":
		op.Kind = AsmInOut
	case "lateout":
		op.Kind = AsmLateOut
	case "const":
		op.Kind = AsmConst
		c.asmConst(&op)
	case "sym":
		op.Kind = AsmSym
		c.asmSym(&op)
	}
	if op.Kind == AsmConst || op.Kind == AsmSym {
		if op.Label == "" {
			c.errAt(line, cAsmLabelRequired, op.Kind.String())
		}
		return op
	}
	if o.Reg().Valid() {
		op.Reg = o.Reg().Text()
	}
	if op.Reg == "reg" || op.Reg == "freg" {
		op.Class = true
	} else if r, ok := arch.Register(op.Reg); !ok {
		c.errAt(line, cAsmRegister, op.Reg, c.r.arch)
	} else if r.Reserved != "" {
		c.errAt(line, cAsmRegisterReserved, op.Reg, r.Reserved)
	}
	switch {
	case op.Kind == AsmIn && op.Expr == 0:
		c.errAt(line, cAsmValue, "`in` needs a value")
	case op.Kind == AsmInOut && op.Expr == 0:
		c.errAt(line, cAsmValue, "`inout` needs the input value; the result field receives the output")
	case (op.Kind == AsmOut || op.Kind == AsmLateOut) && op.Expr != 0:
		c.errAt(line, cAsmValue, "`"+op.Kind.String()+"` takes no value; the result record field receives it")
		c.synth(op.Expr)
	case op.Kind != AsmIn && op.Label == "":
		c.errAt(line, cAsmLabelRequired, op.Kind.String())
	}
	if op.Kind == AsmIn && op.Expr != 0 {
		op.Type = c.asmInput(&op, arch)
		c.asmOperandType(&op, arch)
	}
	return op
}

// An untyped literal takes the register's natural integer width.
func (c *checker) asmInput(op *AsmOperand, arch *asmtable.Architecture) TypeID {
	// No readThrough: a `&x` operand is not a number, and reading through it once handed the
	// callee x's value in place of the address. asmOperandType rejects the reference.
	t := c.vars.resolve(c.synthRead(op.Expr))
	if c.r.Types.Kind(t) != KUntyped {
		return t
	}
	bits := arch.PointerBits()
	if r, ok := arch.Register(op.Reg); ok && !r.Float {
		bits = r.Bits
	}
	natural := map[int]TypeID{8: TyI8, 16: TyI16, 32: TyI32, 64: TyI64}[bits]
	if natural == 0 || c.r.Types.IsFloat(defaultOf(t)) {
		natural = defaultOf(t)
	}
	return c.adopt(c.literalNode(op.Expr), natural)
}

func (c *checker) asmOperandType(op *AsmOperand, arch *asmtable.Architecture) {
	tt := c.r.Types
	t := op.Type
	if t == TyPoison || t == 0 {
		return
	}
	// A byte sequence stands for its data address, which needs no raw pointer and so no ffi.raw capability.
	if tt.Kind(t) == KRef {
		mut, elem := tt.RefMut(t), tt.Node(t).Elem
		op.Bytes = !mut && elem == TyBytes || c.r.isByteBuffer(elem)
		op.Write = mut && c.r.isByteBuffer(elem)
	}
	isPtr := tt.Kind(t) == KPtr || tt.IsCFn(t) || op.Bytes
	isWide := tt.IsInteger(t) && tt.Width(t) > 64
	// A 128-bit integer needs a 128-bit vector register, which the backend
	// only legalizes on a 64-bit target; no general register holds one.
	if isWide && arch.PointerBits() < 64 {
		c.errAt(op.Node, cInt128Unsupported, c.r.TypeString(t))
		return
	}
	if !c.r.cNumeric(t) && !isWide && !isPtr {
		c.errAt(op.Node, c.r.abiCode(t, cAsmOperandType), c.r.TypeString(t))
		return
	}
	bits := arch.PointerBits()
	if !isPtr {
		bits = tt.Bits(t, arch.PointerBits())
	}
	floatBits := arch.FloatBits()
	r, explicit := arch.Register(op.Reg)
	switch {
	case op.Class && op.Reg == "freg" && !tt.IsFloat(t) && bits != floatBits:
		c.errAt(op.Node, cAsmWidth, c.r.TypeString(t), "a floating-point register")
	case explicit && r.Float && !tt.IsFloat(t) && isWide:
		c.errAt(op.Node, cAsmWidth, c.r.TypeString(t), "`"+op.Reg+"`; use `freg` for a 128-bit integer")
	case explicit && r.Float && !tt.IsFloat(t):
		c.errAt(op.Node, cAsmWidth, c.r.TypeString(t), "a floating-point register")
	case op.Class && op.Reg == "reg" && tt.IsFloat(t):
		c.errAt(op.Node, cAsmWidth, c.r.TypeString(t), "`reg`; use `freg`")
	case op.Class && op.Reg == "reg" && isWide:
		c.errAt(op.Node, cAsmWidth, c.r.TypeString(t), "a general register; use `freg`")
	case explicit && !r.Float && bits != r.Bits:
		c.errAt(op.Node, cAsmRegisterWidth, op.Reg, itoa(r.Bits), c.r.TypeString(t), itoa(bits))
	case explicit && r.Float && bits > r.Bits:
		c.errAt(op.Node, cAsmWidth, c.r.TypeString(t), "`"+op.Reg+"`, which is "+itoa(r.Bits)+" bits")
	}
}

func (c *checker) asmConst(op *AsmOperand) {
	if op.Expr == 0 {
		c.errAt(op.Node, cAsmConst)
		return
	}
	t := c.vars.resolve(c.synth(op.Expr))
	if c.r.Types.Kind(t) == KUntyped {
		t = c.adopt(c.literalNode(op.Expr), TyI64)
	}
	op.Type = t
	if lit, ok := c.r.LiteralOf(c.t, c.literalNode(op.Expr)); ok && lit.Kind == LitInt && lit.Int != nil && lit.Int.IsInt64() {
		op.Const = lit.Int.Int64()
		return
	}
	if ent := c.info.Uses[op.Expr]; ent != 0 && c.r.Entities[ent].Kind == EntConst {
		if lit, ok := c.r.ConstValueOf(ent); ok && lit.Kind == LitInt && lit.Int != nil && lit.Int.IsInt64() {
			op.Const = lit.Int.Int64()
			return
		}
	}
	c.errAt(op.Node, cAsmConst)
}

func (c *checker) asmSym(op *AsmOperand) {
	if op.Expr != 0 && (c.t.Kind(op.Expr) == syntax.Ident || c.t.Kind(op.Expr) == syntax.MemberExpr) {
		if h := c.resolveHead(op.Expr); h.kind == headFn {
			info := c.r.Fn(h.ent)
			if info.Abi != "" || info.Export != "" {
				c.r.useEntity(c.f, op.Expr, h.ent)
				c.info.Uses[op.Expr] = h.ent
				op.Sym = h.ent
				return
			}
		}
	}
	c.errAt(op.Node, cAsmSym)
	if op.Expr != 0 && c.t.Kind(op.Expr) != syntax.Ident && c.t.Kind(op.Expr) != syntax.MemberExpr {
		c.synth(op.Expr)
	}
}
