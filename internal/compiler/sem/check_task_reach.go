package sem

// taskReach is the visited set of a search through the declaration graph: entities, not instances, so it is finite.
type taskReach struct {
	ents       map[EntityID]bool
	types      map[TypeID]bool
	found      bool
	containers bool
}

func newTaskReach() *taskReach {
	return &taskReach{ents: map[EntityID]bool{}, types: map[TypeID]bool{}}
}

func (r *Result) reachesNamed(ent EntityID, args []TypeID, reach *taskReach) bool {
	if reach.found {
		// Only a completed negative search makes every visited node reusable.
		clear(reach.ents)
		clear(reach.types)
		reach.found = false
	}
	r.reachEntity(ent, reach)
	for _, a := range args {
		r.reachType(a, reach)
	}
	return reach.found
}

func (r *Result) reachType(t TypeID, reach *taskReach) {
	if reach.found || t == 0 || t == TyPoison || reach.types[t] {
		return
	}
	reach.types[t] = true
	n := r.Types.Node(t)
	switch n.Kind {
	case KFn, KClosure:
		return
	case KIface:
		reach.found = !reach.containers
		return
	case KNamed:
		r.reachEntity(n.Ent, reach)
	}
	r.reachType(n.Elem, reach)
	for _, a := range n.Args {
		r.reachType(a, reach)
	}
}

func (r *Result) reachEntity(ent EntityID, reach *taskReach) {
	if reach.found || reach.ents[ent] || r.Entities[ent].Kind != EntType {
		return
	}
	reach.ents[ent] = true
	if reach.containers && r.isTaskEscapeContainer(ent) || !reach.containers && r.isStdTaskEnt(ent, "Task") {
		reach.found = true
		return
	}
	decl := r.typeDecl(ent)
	switch decl.Form {
	case FormDefined:
		r.reachType(decl.Underlying, reach)
	case FormRecord, FormResource:
		for _, fld := range decl.Fields {
			r.reachType(r.field(fld).Type, reach)
		}
	case FormAdt:
		for _, v := range decl.Variants {
			for _, pt := range r.variant(v).Payload {
				r.reachType(pt, reach)
			}
		}
	}
}
