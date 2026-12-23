package llgen

import (
	midir "kigumi/internal/compiler/mir/ir"
)

// A record is zeroed on entry up to this size; an array is written whole before it is read.
const zeroFrameBytes = 4096

// inPlaceParams names the pointer parameters the body only reads; they use the caller's storage.
func (e *emitter) inPlaceParams(f *midir.Func) map[midir.LocalID]bool {
	s := e.sig
	if s == nil {
		return nil
	}
	from := 0
	if env, ok := e.envOf(f); ok {
		from = len(env.Fields)
	}
	out := map[midir.LocalID]bool{}
	for i := from; i < len(f.Params); i++ {
		if _, ok := e.ssigs[f].param(i); ok {
			continue
		}
		if a := s.param(i); a != nil && !s.byAddress(i) && !e.byValueAgg(a) && e.p.ReadOnlyParam(f, i) {
			out[f.Params[i]] = true
		}
	}
	return out
}

// elideCopies lets a call read a copied aggregate in place; a counted one only
// for a read-only callee that takes it by pointer, since a by-value callee owns
// and drops its copy of the bits.
func (e *emitter) elideCopies(f *midir.Func) map[midir.LocalID]midir.LocalID {
	return e.p.ElidedCopies(f, func(g *midir.Func, k int) bool {
		s := e.directSig(g)
		a := s.param(k)
		return a != nil && !s.byAddress(k) && (!a.counted() || !e.byValueAgg(a) && e.p.ReadOnlyParam(g, k))
	})
}

func (e *emitter) copySource(l midir.LocalID) midir.LocalID {
	for {
		src, ok := e.elide[l]
		if !ok {
			return l
		}
		l = src
	}
}
