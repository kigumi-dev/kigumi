package sem

import "kigumi/internal/compiler/syntax"

// CallLend is a call of a fn-typed parameter inside its own function: the roots of the arguments the
// callback receives. Opaque marks a use the roots cannot describe, such as handing the parameter to another callee.
type CallLend struct {
	Param  EntityID
	Args   CallOrigins
	Opaque bool
}

// receiverLenders are the bodiless std functions that call their one callback with a borrow of the receiver's own storage.
var receiverLenders = map[string]bool{
	"std/array:Array.withMut":        true,
	"std/alloc:Box.withMut":          true,
	"std/prelude:FixedArray.withMut": true,
}

func (c *checker) noteCallLend(callee syntax.NodeID, args []syntax.NodeID) {
	if p := c.polyParam(callee); p != 0 && c.r.Entities[p].Parent == c.fn {
		info := c.r.Fn(c.fn)
		info.CallLends = append(info.CallLends, CallLend{Param: p, Args: c.originsOf(args, 0)})
	}
}

func (c *checker) noteOpaqueLend(p EntityID) {
	if c.r.Entities[p].Parent == c.fn {
		info := c.r.Fn(c.fn)
		info.CallLends = append(info.CallLends, CallLend{Param: p, Opaque: true})
	}
}

// callbackLends fills an EdgeCallback with the call it belongs to; an edge without a call to read keeps no roots.
func (c *checker) callbackLends(from int, fn EntityID, e EffectEdge) EffectEdge {
	edges := *c.edges
	if from >= 0 && from < len(edges) && edges[from].Kind == EdgeCall {
		o := edges[from].CallOrigins
		e.Callee, e.Lends = fn, &o
	}
	return e
}

func (r *Result) writesOnlyLocalLends(e EffectEdge) bool {
	return r.Entities[e.Target].Kind == EntClosure && r.lendsOnlyLocal(e, r.closure(e.Target))
}

// lendsOnlyLocal reports whether every `&mut` the callee hands the closure written by e points into
// storage this call's caller owns outright; any root that is not provably local says no.
func (r *Result) lendsOnlyLocal(e EffectEdge, ci *ClosureInfo) bool {
	if e.Lends == nil || e.Callee == 0 || !ci.OwnMutOnly {
		return false
	}
	info := r.Fn(e.Callee)
	if info.Body == 0 {
		return ci.OwnMut == 1 && receiverLenders[r.intrinsicKey(e.Callee, info)] && r.localRoot(e, argRootSelf, false)
	}
	if e.Param == 0 || !r.nonEscapingParam(e.Param) {
		return false
	}
	seen := false
	for _, l := range info.CallLends {
		if l.Param != e.Param {
			continue
		}
		seen = true
		if l.Opaque {
			return false
		}
		for i := 0; i < 64; i++ {
			if ci.OwnMut&(1<<uint(i)) == 0 {
				continue
			}
			if i >= int(l.Args.ArgCount) || !r.localRoot(e, l.Args.ArgRoots[i], l.Args.Generic&(1<<uint(i)) != 0) {
				return false
			}
		}
	}
	return seen
}

// localRoot says whether a callee-frame root is a fresh local at this call; a root of a type parameter's type
// takes its contents from the operands, so it counts only when none of them holds a `&mut`.
func (r *Result) localRoot(e EffectEdge, root int16, calleeGeneric bool) bool {
	o := e.Lends
	clean := func(bit uint) bool { return (o.Generic|o.Lent)&(1<<bit) == 0 }
	switch {
	case root == argRootLocal:
		return !calleeGeneric && o.Lent == 0
	case root == argRootSelf:
		return o.RecvKnown && o.RecvRoot == argRootLocal && clean(15)
	case root >= 0 && int(root) < int(o.ArgCount):
		return o.ArgRoots[root] == argRootLocal && clean(uint(root))
	}
	return false
}
