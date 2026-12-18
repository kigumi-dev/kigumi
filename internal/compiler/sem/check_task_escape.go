package sem

import (
	"fmt"

	"kigumi/internal/compiler/syntax"
)

func (r *Result) isStdTaskEnt(ent EntityID, names ...string) bool {
	pkg, ok := r.pathIndex["std/task"]
	if !ok || ent == 0 || r.Entities[ent].Pkg != pkg {
		return false
	}
	for _, n := range names {
		if r.Entities[ent].Name == n {
			return true
		}
	}
	return false
}

func (r *Result) checkAsyncTaskReturn(f FileID, at syntax.NodeID, sig TypeID) {
	ret := r.Types.Node(sig).Elem
	r.rejectDriverHolder(f, at, ret, "the result of an async fn")
	r.rejectTaskHolder(f, at, ret, cTaskHandleReturned, r.TypeString(ret), "the result of an async fn")
}

func (r *Result) mutRefHolding(t TypeID, subst map[EntityID]TypeID) taskHolding {
	n := r.Types.Node(t)
	if n.Kind != KRef || n.Flags&flagMut == 0 {
		return taskHolding{}
	}
	elem := n.Elem
	if subst != nil {
		elem = r.Types.Subst(elem, subst)
	}
	return r.taskHoldingOf(elem)
}

// checkTaskEscapeCall rejects a task tree whose result would carry a handle to one of its own children out of it.
func (r *Result) checkTaskEscapeCall(f FileID, n syntax.NodeID, call CallInfo) {
	if len(call.Inst) == 0 || !r.isStdTaskEnt(call.Callee, "spawn", "handoff", "runToCompletion") {
		return
	}
	t := call.Inst[0]
	r.rejectDriverHolder(f, n, t, "the result of a spawned or root task")
	r.rejectTaskHolder(f, n, t, cTaskHandleReturned, r.TypeString(t), "the result of a spawned or root task")
}

type taskEscapeKey struct {
	f FileID
	n syntax.NodeID
}

// isTaskEscapeContainer matches the types that can outlive or leave the task that fills them: Shared, and the cross-task Mutex and channel handles.
func (r *Result) isTaskEscapeContainer(ent EntityID) bool {
	if r.isAllocType(ent, "Shared", "Local") {
		return true
	}
	pkg, ok := r.pathIndex["std/sync"]
	if !ok || r.Entities[ent].Pkg != pkg || r.Entities[ent].Kind != EntType {
		return false
	}
	switch r.Entities[ent].Name {
	case "Mutex", "Sender", "Receiver":
		return true
	}
	return false
}

func (r *Result) checkTaskEscapeArgs(f FileID, n syntax.NodeID, ent EntityID, args []TypeID) {
	r.checkTaskEscapeArgsWithReach(f, n, ent, args, newTaskReach())
}

func (r *Result) checkTaskEscapeArgsWithReach(f FileID, n syntax.NodeID, ent EntityID, args []TypeID, reach *taskReach) {
	key := taskEscapeKey{f, n}
	if r.taskEscapeSeen[key] {
		return
	}
	if !r.reachesNamed(ent, args, reach) {
		return
	}
	var scan escapeScan
	r.escapeThroughNamed(ent, args, map[TypeID]bool{}, &scan)
	if scan.hit {
		if r.taskEscapeSeen == nil {
			r.taskEscapeSeen = map[taskEscapeKey]bool{}
		}
		r.taskEscapeSeen[key] = true
		r.errAt(f, n, cTaskHandleStored, r.TypeString(scan.holder), scan.container)
		return
	}
	for _, h := range scan.hidden {
		r.deferHiddenTask(f, n, h.ifaces, cTaskHandleStored, r.TypeString(h.holder), h.container)
	}
}

// escapeScan is what a search through one type finds: the first `Task` handle stored in an escape container, or the
// interfaces that may hide one.
type escapeScan struct {
	hit       bool
	holder    TypeID
	container string
	hidden    []hiddenEscape
	states    map[string]bool
	need      func(TypeID, string)
}

type hiddenEscape struct {
	holder    TypeID
	container string
	ifaces    []TypeID
}

// escapeThroughNamed looks for an escape container at any depth of the instance ent[args], through aliases and the fields
// of user types with the instance's type arguments substituted.
func (r *Result) escapeThroughNamed(ent EntityID, args []TypeID, seen map[TypeID]bool, scan *escapeScan) {
	if r.isTaskEscapeContainer(ent) {
		for _, a := range args {
			if scan.need != nil {
				scan.need(a, r.Entities[ent].Name)
			}
			h := r.taskHoldingOf(a)
			if h.hit {
				scan.hit, scan.holder, scan.container = true, a, r.Entities[ent].Name
				return
			}
			if len(h.ifaces) > 0 {
				scan.hidden = append(scan.hidden, hiddenEscape{a, r.Entities[ent].Name, h.ifaces})
				return
			}
		}
		return
	}
	if r.Entities[ent].Kind == EntAlias {
		r.escapeIn(r.Types.Subst(r.aliasType(ent), instSubst(r.aliasParams[ent], args)), seen, scan)
		return
	}
	if r.Entities[ent].Kind != EntType || len(args) == 0 {
		return
	}
	key := fmt.Sprint(ent)
	for _, a := range args {
		h := r.taskHoldingOf(a)
		key += fmt.Sprint("/", h.hit, ":", h.params, ":", h.ifaces)
	}
	if scan.states == nil {
		scan.states = map[string]bool{}
	}
	if scan.states[key] {
		return
	}
	scan.states[key] = true
	decl := r.typeDecl(ent)
	subst := instSubst(decl.Params, args)
	switch decl.Form {
	case FormDefined:
		r.escapeIn(r.Types.Subst(decl.Underlying, subst), seen, scan)
	case FormRecord, FormResource:
		for _, fld := range decl.Fields {
			r.escapeIn(r.Types.Subst(r.field(fld).Type, subst), seen, scan)
		}
	case FormAdt:
		for _, v := range decl.Variants {
			for _, pt := range r.variant(v).Payload {
				r.escapeIn(r.Types.Subst(pt, subst), seen, scan)
			}
		}
	}
}

func (r *Result) escapeIn(t TypeID, seen map[TypeID]bool, scan *escapeScan) {
	if scan.hit || t == 0 || t == TyPoison || seen[t] {
		return
	}
	seen[t] = true
	n := r.Types.Node(t)
	switch n.Kind {
	case KFn, KClosure:
		return
	case KNamed:
		r.escapeThroughNamed(n.Ent, n.Args, seen, scan)
	}
	if n.Elem != 0 {
		r.escapeIn(n.Elem, seen, scan)
	}
	for _, a := range n.Args {
		r.escapeIn(a, seen, scan)
	}
}

// IsTaskType reports whether t is a `std/task` `Task[T]` handle.
func (r *Result) IsTaskType(t TypeID) bool {
	n := r.Types.Node(t)
	return n.Kind == KNamed && r.Entities[n.Ent].Kind == EntType && r.isStdTaskEnt(n.Ent, "Task")
}

// IsTaskYieldNow reports whether ent is `task.yieldNow`, whose Future holds no executor state.
func (r *Result) IsTaskYieldNow(ent EntityID) bool {
	return r.isStdTaskEnt(ent, "yieldNow")
}

// IsChannelWait reports whether ent is a channel's send or receive wait, whose Future holds the channel and no executor state.
func (r *Result) IsChannelWait(ent EntityID) bool {
	pkg, ok := r.pathIndex["std/sync"]
	if !ok || ent == 0 || r.Entities[ent].Pkg != pkg {
		return false
	}
	name := r.Entities[ent].Name
	return name == "sendWait" || name == "recvWait"
}

// IsTaskRunToCompletion reports whether ent is `Executor.runToCompletion`, which finishes its future and every task it spawns before returning.
func (r *Result) IsTaskRunToCompletion(ent EntityID) bool {
	return r.Entities[ent].Kind == EntFn && r.isStdTaskEnt(ent, "runToCompletion")
}
