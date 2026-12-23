package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

func (c *checker) recordReqFieldCallSite(n syntax.NodeID, req EntityID, base syntax.NodeID, args []syntax.NodeID) {
	recv := c.r.chainFieldEnt(c.f, base)
	if recv == 0 {
		return
	}
	site := methodFieldCallSite{file: c.f, node: n, caller: c.fn, recv: recv, req: req, args: args}
	c.r.methodFieldCalls = append(c.r.methodFieldCalls, site)
	c.r.applyMethodFieldWrites(site)
}

func (c *checker) recordBorrowFieldCallSites(n syntax.NodeID, fn EntityID, args []syntax.NodeID) {
	info := c.r.Fn(fn)
	for i, param := range info.Params {
		if i >= len(args) {
			continue
		}
		owner, ok := c.r.recordParamOwner(param)
		if !ok {
			continue
		}
		recv := c.r.chainFieldEnt(c.f, args[i])
		if recv == 0 {
			continue
		}
		site := methodFieldCallSite{file: c.f, node: n, caller: c.fn, recv: recv, callee: fn, srcParam: param, owner: owner, args: args}
		c.r.methodFieldCalls = append(c.r.methodFieldCalls, site)
		c.r.applyMethodFieldWrites(site)
	}
}

func (r *Result) recordParamOwner(param EntityID) (EntityID, bool) {
	t := r.Entities[param].Type
	if !r.Types.RefMut(t) {
		return 0, false
	}
	elem := r.Types.Node(t).Elem
	switch r.Types.Kind(elem) {
	case KNamed:
		return r.Types.Node(elem).Ent, true
	case KParam, KIface:
		return 0, true
	}
	return 0, false
}

func (r *Result) noteFieldKey(key fieldFnKey) {
	if r.fieldsByEnt == nil {
		r.fieldsByEnt = map[EntityID][]EntityID{}
	}
	if !slices.Contains(r.fieldsByEnt[key.Ent], key.Field) {
		r.fieldsByEnt[key.Ent] = append(r.fieldsByEnt[key.Ent], key.Field)
	}
}

func (r *Result) writtenFields(ent EntityID) []EntityID {
	var fields []EntityID
	for _, f := range r.fieldsByEnt[ent] {
		k := fieldFnKey{Ent: ent, Field: f}
		_, known := r.knownFieldFn[k]
		_, param := r.fieldParamEnts[k]
		_, witness := r.fieldWitnessOf[k]
		if known || param || witness || r.fieldWitnessPoisoned[k] {
			fields = append(fields, f)
		}
	}
	slices.Sort(fields)
	return fields
}
