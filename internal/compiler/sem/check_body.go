package sem

func (r *Result) checkTestBody(id EntityID) {
	e := &r.Entities[id]
	body := r.tree(e.File).View(e.Node).AsTestDecl().Body().ID()
	// A test body gets its own output scope so a helper in an ordinary file
	// cannot print, while `_test.kg` helpers and test blocks can.
	testScope := r.testBodyScope(e.File, e.Node)
	scope := r.newScope(ScopeFn, testScope, e.File, e.Node)
	r.Scopes[scope].Fn = id
	var edges []EffectEdge
	c := r.newChecker(e.File, id, scope, r.unitResult(), &edges)
	r.Bodies = append(r.Bodies, BodyRef{Fn: id, File: e.File, Node: body})
	c.checkBodyBlock(body)
	c.settleExclusive()
	c.settleInlineAt(true)
	c.flushFieldWrites()
	c.dropsAtScopeExit(nil)
	r.Fn(id).Edges = edges
}

func (r *Result) unitResult() TypeID { return r.Types.Result(TyUnit, r.Types.errorType()) }
