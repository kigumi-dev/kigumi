package sem

import "kigumi/internal/compiler/syntax"

// varStore is the per-body table of inference variables: a
// union-find with bindings, pending literals and a trail for rollback.
type varStore struct {
	r       *Result
	binding []TypeID // 0 = unbound
	pending []uint8  // 0 none, 1 int, 2 float
	lits    [][]syntax.NodeID
	origin  []syntax.NodeID
	names   []string
	hint    []TypeID
	// notes replace the hint of an infer-unresolved error for a variable whose call wrote a prefix of the type arguments.
	notes map[uint32]string
	// lifetimeDefault is a lifetime var's settle() fallback,
	// 0 for an ordinary type-parameter variable (still cInferUnresolved).
	lifetimeDefault []TypeID
	// lifetimeLabel is lifetimeDefault when the function being checked declares it, the only lifetime a diagnostic shows.
	lifetimeLabel []TypeID
	// lifetimeParams is the declared lifetime parameter each lifetime var instantiates.
	lifetimeParams map[uint32]EntityID
	valueVars      map[uint32]bool
	// emptyArrays are the element variables of `[]` literals, whose failure to settle is E2324.
	emptyArrays map[uint32]bool
	// keepOpen variables wait for a body boundary instead of settling at each statement.
	keepOpen []bool
	// letOpen variables are unannotated let type parameters that later uses may resolve.
	letOpen []bool
	// intLocal variables are unannotated integer-literal locals inferred from their uses.
	intLocal []bool
	// intDepth is the lambda/function boundary depth that declared an intLocal variable.
	intDepth []int
	// localInit is the initializer expression of an intLocal declaration, adopted at settlement.
	localInit []syntax.NodeID
	intDone   []bool
	first     int // first variable created since the last boundary
	trail     []varTrail
	resolved  map[TypeID]*varResolution
}

// varTrail records one binding plus the target-variable metadata a KVar-to-KVar bind changed.
type varTrail struct {
	from       uint32
	to         uint32
	hasTo      bool
	oldPending uint8
	oldLits    int
	oldKeep    bool
	oldLet     bool
	oldLocal   bool
	oldDepth   int
}

func newVarStore(r *Result) *varStore { return &varStore{r: r} }

func (v *varStore) fresh(origin syntax.NodeID, name string) TypeID {
	v.binding = append(v.binding, 0)
	v.pending = append(v.pending, 0)
	v.lits = append(v.lits, nil)
	v.origin = append(v.origin, origin)
	v.names = append(v.names, name)
	v.hint = append(v.hint, 0)
	v.lifetimeDefault = append(v.lifetimeDefault, 0)
	v.lifetimeLabel = append(v.lifetimeLabel, 0)
	v.keepOpen = append(v.keepOpen, false)
	v.letOpen = append(v.letOpen, false)
	v.intLocal = append(v.intLocal, false)
	v.intDepth = append(v.intDepth, 0)
	v.localInit = append(v.localInit, 0)
	v.intDone = append(v.intDone, false)
	return v.r.Types.Var(uint32(len(v.binding) - 1))
}

// fnHint is the fn shape a variable's type parameter demands through an Fn constraint.
func (v *varStore) fnHint(t TypeID) TypeID {
	if i, ok := v.index(v.resolve(t)); ok {
		return v.hint[i]
	}
	return 0
}

// poison binds every unbound variable inside t to TyPoison so that a
// reported error is not followed by an infer-unresolved error.
func (v *varStore) poison(t TypeID) {
	t = v.resolve(t)
	if t == 0 || !v.r.Types.ContainsVar(t) {
		return
	}
	n := v.r.Types.Node(t)
	if n.Kind == KVar {
		if v.intLocal[n.Var] {
			if v.binding[n.Var] == 0 && v.pending[n.Var] == 1 {
				v.setBinding(n.Var, TyI64)
			}
			return
		}
		v.setBinding(n.Var, TyPoison)
		return
	}
	v.poison(n.Elem)
	for _, a := range n.Args {
		v.poison(a)
	}
}

func (v *varStore) boundary() { v.first = len(v.binding) }

func (v *varStore) index(t TypeID) (uint32, bool) {
	n := v.r.Types.Node(t)
	if n.Kind != KVar {
		return 0, false
	}
	return n.Var, true
}

// pendingIndex is index for an unbound variable that already carries a pending literal default.
func (v *varStore) pendingIndex(t TypeID) (uint32, bool) {
	i, ok := v.index(v.resolve(t))
	if !ok || v.pending[i] == 0 {
		return 0, false
	}
	return i, true
}

// resolve replaces bound variables inside t, recursively.
func (v *varStore) resolve(t TypeID) TypeID {
	if t == 0 || !v.r.Types.ContainsVar(t) {
		return t
	}
	tt := v.r.Types
	cached := v.resolution(t)
	if cached.value != 0 {
		return cached.value
	}
	v.r.resolveMisses++
	n := tt.Node(t)
	if n.Kind == KVar {
		cached.value = t
		if b := v.binding[n.Var]; b != 0 {
			cached.value = v.resolve(b)
			if cached.source == 0 {
				v.depend(t, b)
				cached.source = b
			}
		}
		return cached.value
	}
	args := make([]TypeID, len(n.Args))
	changed := false
	for i, a := range n.Args {
		args[i] = v.resolve(a)
		changed = changed || args[i] != a
	}
	elem, lifetime := v.resolve(n.Elem), v.resolve(n.Lifetime)
	if !cached.linked {
		v.depend(t, n.Elem)
		v.depend(t, n.Lifetime)
		for _, a := range n.Args {
			v.depend(t, a)
		}
		cached.linked = true
	}
	cached.value = t
	if !changed && elem == n.Elem && lifetime == n.Lifetime && n.Kind != KFn {
		return t
	}
	cached.value = tt.Intern(tt.absorbEscMarks(typeNode{Kind: n.Kind, Flags: n.Flags, Ent: n.Ent, Elem: elem, Lifetime: lifetime, Var: n.Var, Args: args}))
	return cached.value
}

func (v *varStore) bind(i uint32, t TypeID) {
	v.trail = append(v.trail, varTrail{from: i})
	v.setBinding(i, t)
}

// openKeep reports whether t is an unresolved variable that must survive statement boundaries.
func (v *varStore) openKeep(t TypeID) bool {
	t = v.resolve(t)
	i, ok := v.index(t)
	return ok && v.keepOpen[i]
}

// pendingIntLocal reports whether t is an unbound integer-local variable with a pending integer literal.
func (v *varStore) pendingIntLocal(t TypeID) bool {
	t = v.resolve(t)
	i, ok := v.index(t)
	return ok && v.intLocal[i] && v.pending[i] == 1
}

// openIntLocal reports whether t is an unresolved integer-local variable.
func (v *varStore) openIntLocal(t TypeID) bool {
	t = v.resolve(t)
	i, ok := v.index(t)
	return ok && v.intLocal[i]
}

// containsOpenKeep recursively reports whether t still mentions a keep-open variable.
func (v *varStore) containsOpenKeep(t TypeID) bool {
	t = v.resolve(t)
	if t == 0 || !v.r.Types.ContainsVar(t) {
		return false
	}
	n := v.r.Types.Node(t)
	if n.Kind == KVar {
		return v.keepOpen[n.Var]
	}
	if v.containsOpenKeep(n.Elem) {
		return true
	}
	for _, a := range n.Args {
		if v.containsOpenKeep(a) {
			return true
		}
	}
	return false
}

func (v *varStore) notePendingForVar(t TypeID, node syntax.NodeID) {
	t = v.resolve(t)
	if i, ok := v.index(t); ok {
		v.notePending(i, node)
	}
}

func (v *varStore) markEmptyArray(i uint32) {
	if v.emptyArrays == nil {
		v.emptyArrays = map[uint32]bool{}
	}
	v.emptyArrays[i] = true
}

// note sets the hint shown if the variable behind t is never inferred.
func (v *varStore) note(t TypeID, text string) {
	if i, ok := v.index(t); ok {
		if v.notes == nil {
			v.notes = map[uint32]string{}
		}
		v.notes[uint32(i)] = text
	}
}
