package sem

import (
	"slices"
	"strconv"
)

// EffectSummary is what a body may do: Pure and Noalloc (allocation-free) are the
// contracts, and Default means every allocation in its dynamic extent sits
// inside an `allocator` block.
type EffectSummary struct {
	Pure    bool
	Noalloc bool
	Default bool
	Known   bool
	// MutSelf and MutParams record caller-visible storage this body changes:
	// the receiver and the bitset indexed by explicit parameter position.
	// MutOnly says parameter mutation is the sole reason Pure is false, so a
	// caller passing fresh locals may still be pure.
	MutSelf   bool
	MutParams uint64
	MutOnly   bool
}

// inferDefault settles Default for every body: it starts true and drops to
// false when an unscoped edge needs the ambient allocator.
func (r *Result) inferDefault(nodes []EntityID) {
	for _, id := range nodes {
		r.summaryPtr(id).Default = true
	}
	if r.noDefault {
		r.markBoundSlots(nodes)
	}
	for changed := true; changed; {
		changed = false
		for _, id := range nodes {
			s := r.summaryPtr(id)
			if !s.Default {
				continue
			}
			for _, e := range r.edgesOf(id) {
				if !r.edgeAllowsDefault(id, e) {
					s.Default, changed = false, true
					break
				}
			}
			if r.noDefault && s.Default && r.badDefaultSite(id) {
				s.Default, changed = false, true
			}
		}
	}
}

// defaultOf is a callee's Default: a bodiless function needs the ambient
// allocator unless it never allocates.
func (r *Result) defaultOf(id EntityID) bool {
	e := &r.Entities[id]
	if e.Kind == EntClosure {
		return r.closure(id).Summary.Default
	}
	if e.Kind != EntFn && e.Kind != EntContract && e.Kind != EntImplicitMain && e.Kind != EntTest {
		return true
	}
	if r.Fn(id).Body == 0 {
		return r.summary(id).Noalloc || r.bodilessAllocExplicit(id)
	}
	return r.Fn(id).Summary.Default
}

func (r *Result) edgeAllowsDefault(owner EntityID, e EffectEdge) bool {
	if e.Scoped {
		return true
	}
	switch e.Kind {
	case EdgeAlloc:
		return r.profileDeferred(e) || r.copyCondition(owner, e)
	case EdgeCall, EdgeWitness:
		return r.boundLocal(e) != 0 || r.defaultOf(e.Target)
	case EdgeCallback:
		if e.Param != 0 && !slices.Contains(r.Fn(r.Entities[e.Param].Parent).CalledParams, e.Param) {
			return true
		}
		if e.Target != 0 {
			return r.defaultOf(e.Target)
		}
		return false
	}
	return true
}

// Foreign code calls an export(C) function without going through the entry, so each is a root of its own.
func (r *Result) allocRoots() []EntityID {
	var roots []EntityID
	if entry := r.MainFn(); entry != 0 {
		roots = append(roots, entry)
	}
	for id := 1; id < len(r.Entities); id++ {
		e := &r.Entities[id]
		if e.Flags&EfPoison != 0 || r.Packages[e.Pkg].Std {
			continue
		}
		if e.Kind == EntTest {
			roots = append(roots, EntityID(id))
			continue
		}
		if e.Kind != EntFn {
			continue
		}
		if info := r.Fn(EntityID(id)); info.Export != "" && info.Body != 0 {
			roots = append(roots, EntityID(id))
		}
	}
	return roots
}

// AllocProfileRoots lists the roots a restricting allocation profile checks, with the flag that chose it.
func (r *Result) AllocProfileRoots() ([]EntityID, string) {
	switch {
	case r.recoverableOnly:
		return r.allocRoots(), "--profile recoverable-only"
	case r.noDefault:
		return r.allocRoots(), "--allocator none"
	}
	return nil, ""
}

// checkDefaultAllocator enforces `allocator = none` at every root: the first
// edge that reaches the ambient allocator is reported.
func (r *Result) checkDefaultAllocator() {
	for _, root := range r.allocRoots() {
		if r.defaultOf(root) {
			continue
		}
		reported := false
		for _, e := range r.edgesOf(root) {
			if r.edgeAllowsDefault(root, e) {
				continue
			}
			reported = true
			if r.reportStorageAlloc(e) {
				break
			}
			what := "this allocation"
			switch {
			case e.Kind == EdgeAlloc && e.Why == whyWitnessBind:
				what = "binding the witnesses of `" + r.implName(e.Target) + "`"
			case e.Kind == EdgeCall || e.Kind == EdgeWitness || e.Kind == EdgeCallback && e.Target != 0:
				what = "`" + r.Entities[e.Target].Name + "`"
				if why := r.externFactWhy(e); why != "" {
					what += ", " + why + ","
				} else if why := r.defaultWhy(e.Target, 8); why != "" {
					what += ", which " + why + ","
				}
				if b, ok := r.bindIn(e.Target, func(x EffectEdge) bool { return !r.edgeAllowsDefault(e.Target, x) }); ok {
					what += ", which binds the witnesses of `" + r.implName(b.Target) + "` for a call,"
				}
			}
			r.errAt(e.File, e.Node, cNoDefaultAllocator, what)
			break
		}
		if !reported {
			r.reportDefaultSite(root)
		}
	}
}

// externFactWhy says which declaration an extern callee still needs, "" when e does not call one.
func (r *Result) externFactWhy(e EffectEdge) string {
	if t := r.Fn(e.Target); e.Kind != EdgeCall || t.Abi == "" || t.Body != 0 {
		return ""
	}
	if r.Packages[r.Entities[e.Target].Pkg].Header {
		return "imported from a C header, needs `alloc: \"none\"` on its `Header` record (a trusted declaration, not checked)"
	}
	return "an `extern` function without `@alloc(none)` on it or its `extern` block (a trusted declaration, not checked)"
}

// badDefaultSite: a call in id's body hands a generic an impl or a type whose use needs the ambient allocator.
func (r *Result) badDefaultSite(id EntityID) bool {
	if _, _, _, bad := r.badSiteOf(id, r.defaultOf); bad {
		return true
	}
	_, _, bad := r.badCopySiteOf(id)
	return bad
}

// siteWhy says which instantiation in id's body needs the ambient allocator, "" when none does.
func (r *Result) siteWhy(id EntityID) string {
	if s, impl, req, bad := r.badSiteOf(id, r.defaultOf); bad {
		what := "instantiates `" + r.Entities[s.fn].Name + "`"
		if impl != 0 {
			what += " with `" + r.implName(impl) + "` as `" + r.reqName(req) + "`"
		}
		return what + r.siteAt(s)
	}
	if s, t, bad := r.badCopySiteOf(id); bad {
		return "instantiates `" + r.Entities[s.fn].Name + "` with `" + r.TypeString(t) + "`, whose copy allocates" + r.siteAt(s)
	}
	return ""
}

func (r *Result) siteAt(s pendingWitnessCallback) string {
	tree := r.tree(s.file)
	return " (line " + strconv.Itoa(tree.File.Line(tree.Span(s.node).Start)) + ")"
}

// defaultWhy follows the first failing edge down from id to the instantiation that needs the ambient allocator.
func (r *Result) defaultWhy(id EntityID, depth int) string {
	if why := r.siteWhy(id); why != "" {
		return why
	}
	if depth == 0 {
		return ""
	}
	for _, e := range r.edgesOf(id) {
		if e.Target != 0 && (e.Kind == EdgeCall || e.Kind == EdgeCallback) && !r.edgeAllowsDefault(id, e) && !r.defaultOf(e.Target) {
			if why := r.externFactWhy(e); why != "" {
				return "calls `" + r.Entities[e.Target].Name + "`, " + why
			}
			if why := r.defaultWhy(e.Target, depth-1); why != "" {
				return "calls `" + r.Entities[e.Target].Name + "`, which " + why
			}
		}
	}
	return ""
}

// reportDefaultSite reports the first call in root that instantiates a generic with something that needs the ambient allocator.
func (r *Result) reportDefaultSite(root EntityID) {
	if s := r.firstDefaultSite(root); s != nil {
		r.errAt(s.file, s.node, cNoDefaultAllocator, "`"+r.Entities[root].Name+"`, which "+r.siteWhy(root)+",")
	}
}

func (r *Result) firstDefaultSite(id EntityID) *pendingWitnessCallback {
	if s, _, _, bad := r.badSiteOf(id, r.defaultOf); bad {
		return &s
	}
	if s, _, bad := r.badCopySiteOf(id); bad {
		return &s
	}
	return nil
}

func effectsText(m Effects) string {
	out := ""
	for _, e := range []struct {
		bit  Effects
		name string
	}{{EffPure, "pure"}, {EffAsync, "async"}, {EffUnsafe, "unsafe"}} {
		if m&e.bit != 0 {
			if out != "" {
				out += " "
			}
			out += e.name
		}
	}
	return out
}
