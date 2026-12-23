package llgen

import (
	"fmt"
	"strings"

	midir "kigumi/internal/compiler/mir/ir"
)

// aggByValueBytes is the largest aggregate the direct ABI passes as a
// first-class value: two machine words, capped by the C ABI's own aggregate
// register limit (the Microsoft x64 convention moves at most 8 bytes). A
// larger aggregate travels as a pointer to caller storage; the callee reads it
// where it stands unless it writes the parameter.
func (e *emitter) aggByValueBytes() int {
	n := 2 * e.layout.PtrBits / 8
	if lim := e.layout.ABI.AggregateRegBytes; lim > 0 && lim < n {
		n = lim
	}
	return n
}

func (e *emitter) byValueAgg(a *aggInfo) bool {
	return a.Size <= int64(e.aggByValueBytes()) && !a.holdsArray()
}

// A nil entry means that position stays a val.
type aggSig struct {
	Params []*aggInfo
	Refs   []midir.RefKind
	Ret    *aggInfo
}

func (s *aggSig) byAddress(i int) bool {
	return s != nil && i < len(s.Refs) && s.Refs[i] != midir.ByValue
}

func (e *emitter) passesByValue(s *aggSig, i int) bool {
	a := s.param(i)
	return a != nil && !s.byAddress(i) && e.byValueAgg(a)
}

func (s *aggSig) param(i int) *aggInfo {
	if s == nil || i >= len(s.Params) {
		return nil
	}
	return s.Params[i]
}

func (e *emitter) directSig(f *midir.Func) *aggSig {
	if s, ok := e.sigs[f]; ok {
		return s
	}
	s := e.computeSig(f)
	e.sigs[f] = s
	return s
}

// computeSig reads the signature MIR fixed, so a call site and the
// definition always agree.
func (e *emitter) computeSig(f *midir.Func) *aggSig {
	d := f.DSig
	if d == nil {
		return nil
	}
	s := &aggSig{Params: make([]*aggInfo, len(f.Params)), Refs: make([]midir.RefKind, len(f.Params))}
	for i := range f.Params {
		if t := d.Param(i); t != 0 {
			s.Params[i], _ = e.agg(t)
			s.Refs[i] = d.Ref(i)
		}
	}
	if d.Ret != 0 {
		s.Ret, _ = e.agg(d.Ret)
	}
	return s
}

func (e *emitter) sigHeader(f *midir.Func, s *aggSig) string {
	ret, params := "ptr", []string{}
	ss := e.ssigs[f]
	if r, ok := ss.ret(); ok {
		ret = r.Ty.String()
	}
	if s != nil && s.Ret != nil {
		if e.byValueAgg(s.Ret) {
			ret = s.Ret.Name
		} else {
			ret, params = "void", append(params, "ptr %sret")
		}
	}
	from := 0
	if env, ok := e.envOf(f); ok {
		params, from = append(params, "ptr %env"), len(env.Fields)
	}
	for i := from; i < len(f.Params); i++ {
		if info, ok := ss.param(i); ok {
			params = append(params, fmt.Sprintf("%s %%p%d", info.Ty, i))
			continue
		}
		if e.passesByValue(s, i) {
			params = append(params, fmt.Sprintf("%s %%p%d", s.param(i).Name, i))
			continue
		}
		params = append(params, fmt.Sprintf("ptr %%p%d", i))
	}
	return fmt.Sprintf("define %s %s(%s)", ret, e.sym(f), strings.Join(params, ", "))
}

func (e *emitter) storeParams(sb *strings.Builder, f *midir.Func, s *aggSig) {
	from := 0
	if env, ok := e.envOf(f); ok {
		for i, fld := range env.Fields {
			e.loadLeaf(sb, f, fld, e.fieldPtr(sb, env, "%env", i), f.Params[i])
		}
		from = len(env.Fields)
	}
	for i := from; i < len(f.Params); i++ {
		prm := f.Params[i]
		if info, ok := e.ssigs[f].param(i); ok {
			if !e.isScalar(prm) {
				panic(fmt.Sprintf("llgen: %s: register parameter %%l%d is boxed in the body", f.Name, prm))
			}
			fmt.Fprintf(sb, "  store %s %%p%d, ptr %%l%d\n", info.Ty, i, prm)
			continue
		}
		a := s.param(i)
		if a == nil {
			fmt.Fprintf(sb, "  store ptr %%p%d, ptr %%l%d\n", i, prm)
			continue
		}
		e.requireDirect(prm, "parameter")
		if s.byAddress(i) {
			e.addrParam(sb, prm, i)
			continue
		}
		if e.byValueAgg(a) {
			fmt.Fprintf(sb, "  store %s %%p%d, ptr %s\n", a.Name, i, aggPtr(prm))
			continue
		}
		if e.inPlace[prm] {
			fmt.Fprintf(sb, "  %s = getelementptr i8, ptr %%p%d, i64 0\n", aggPtr(prm), i)
			continue
		}
		copyAgg(sb, a, aggPtr(prm), fmt.Sprintf("%%p%d", i))
	}
}
