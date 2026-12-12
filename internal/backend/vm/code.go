package vm

import (
	"sync/atomic"

	midir "kigumi/internal/compiler/mir/ir"
	"kigumi/internal/compiler/sem"
)

// funcCode holds per-instruction facts a run resolves once per function.
type funcCode struct {
	blocks [][]instCode
}

type instCode struct {
	bin        bop
	nk         int
	konst      *obj
	call       atomic.Pointer[callPlan]
	clo        atomic.Pointer[closurePlan]
	inlineCopy bool
	// lend hands a read-only callee the same object with a count of its own, not a copy.
	lend bool
	// typeTest caches an OpIsType's instance.Test, plus one so zero is unset; canon the identity of the static
	// type a box, test or record names.
	typeTest atomic.Int32
	canon    atomic.Uint32
}

type planKind uint8

const (
	planSlow planKind = iota
	planLowered
	planHost
	planStd
)

type callPlan struct {
	kind    planKind
	f       *midir.Func
	code    *funcCode
	host    hostFn
	ent     sem.EntityID
	key     string
	lowered bool
}

var slowPlan = &callPlan{kind: planSlow}

func (m *Machine) codeFor(f *midir.Func) *funcCode {
	if c, ok := m.sh.codes.Load(f); ok {
		return c.(*funcCode)
	}
	c, _ := m.sh.codes.LoadOrStore(f, m.decode(f))
	return c.(*funcCode)
}

func (m *Machine) decode(f *midir.Func) *funcCode {
	c := &funcCode{blocks: make([][]instCode, len(f.Blocks))}
	for b := range f.Blocks {
		insts := f.Blocks[b].Insts
		ics := make([]instCode, len(insts))
		for k := range insts {
			in, ic := &insts[k], &ics[k]
			switch in.Op {
			case midir.OpBinary:
				ic.bin = bopOf(in.Str)
			case midir.OpUnary:
				if in.Str == "cast" {
					ic.nk = m.numKind(in.Type)
				}
			case midir.OpConst:
				ic.konst = m.scalarConst(in)
			}
		}
		c.blocks[b] = ics
	}
	readOnly := func(g *midir.Func, k int) bool { return m.p.ReadOnlyParam(g, k) }
	if elided := m.p.ElidedCopies(f, readOnly); len(elided) > 0 {
		for b := range f.Blocks {
			for k := range f.Blocks[b].Insts {
				if in := &f.Blocks[b].Insts[k]; in.Op == midir.OpShare {
					if _, ok := elided[in.Dst]; ok {
						c.blocks[b][k].lend = true
					}
				}
			}
		}
	}
	for _, store := range m.p.CopyStores(f) {
		c.blocks[store.Block][store.Share].inlineCopy = true
	}
	return c
}

// scalarConst is the shared immortal a scalar, string or bytes literal evaluates to, as llgen's static slots are.
func (m *Machine) scalarConst(in *midir.Inst) *obj {
	v := m.constant(in)
	switch v.k {
	case kInt, kFloat, kChar, kStr, kBytes:
		m.immortalize(v)
		return v
	case kBool, kUnit:
		return v
	}
	m.release(v)
	return nil
}

func (m *Machine) planFor(in *midir.Inst, ic *instCode) *callPlan {
	if p := ic.call.Load(); p != nil {
		return p
	}
	p := m.planCall(in)
	if p == nil {
		p = slowPlan
	}
	ic.call.Store(p)
	return p
}

// planCall mirrors callEntity's choice; nil leaves the call to callEntity.
func (m *Machine) planCall(in *midir.Inst) *callPlan {
	ent := in.Ent
	e := m.r.Entity(ent)
	isFn := e.Kind == sem.EntFn
	if isFn {
		info := m.r.Fn(ent)
		if info.Abi != "" || info.Naked || m.r.Entity(e.Parent).Kind == sem.EntInterface {
			return nil
		}
	}
	f, lowered := m.lowered(ent)
	if isFn && e.Flags&sem.EfStd != 0 {
		key := m.stdKey(ent)
		if m.opts.Sandbox && hostEffect(key) {
			return nil
		}
		if h, ok := m.hostFor(in.Prov, key); ok && m.hostWins(key, lowered) {
			return &callPlan{kind: planHost, host: h, ent: ent, key: key, lowered: lowered}
		}
	}
	if lowered {
		return &callPlan{kind: planLowered, f: f, code: m.codeFor(f)}
	}
	return &callPlan{kind: planStd, ent: ent, key: m.stdKey(ent)}
}

func (m *Machine) gather(loc []*obj, ids []midir.LocalID) []*obj {
	out := m.argSlice(len(ids))
	for i, a := range ids {
		out[i] = loc[a]
	}
	return out
}

const argSlabSize = 64

// argSlice carves from a chunk and never reuses it, since a callee may keep its arguments.
func (m *Machine) argSlice(n int) []*obj {
	if n > argSlabSize/4 {
		return make([]*obj, n)
	}
	if len(m.slab) < n {
		m.slab = make([]*obj, argSlabSize)
	}
	s := m.slab[:n:n]
	m.slab = m.slab[n:]
	return s
}
