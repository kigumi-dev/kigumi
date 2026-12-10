package sem

// sessionBinding reports a `let` at the top of a REPL cell body, which later cells may read.
func (r *Result) sessionBinding(id EntityID) bool {
	if r.mod.SessionCell == nil {
		return false
	}
	e := &r.Entities[id]
	if e.Parent == 0 || e.Kind != EntLocal || !r.mod.SessionCell(r.Entities[e.Parent].Name) {
		return false
	}
	s := &r.Scopes[r.local(id).Scope]
	return s.Kind == ScopeBlock && r.Scopes[s.Parent].Kind == ScopeFn && r.Scopes[s.Parent].Fn == e.Parent
}
