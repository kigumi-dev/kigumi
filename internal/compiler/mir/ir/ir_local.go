package ir

import "kigumi/internal/compiler/sem"

// A local is appended when it is created or bound, so f.Locals order is
// creation order; the ownership plan reads a higher LocalID as a later-created
// value when it orders releases.
type Local struct {
	Name string
	Type sem.TypeID
	Ent  sem.EntityID
	Cell bool
	// Borrowed marks a `self` / `mut self` receiver: an alias of the
	// caller's value that the method neither owns nor may move out.
	Borrowed bool
	// Cross marks a local PlanDirect made for one crossing: the crossing
	// owns what it holds, the ownership plan having run before it existed.
	Cross bool
	// FullExpr numbers the full expression that created a temporary (0: none);
	// one holding a resource is released at that expression's end.
	FullExpr int32
}

// Immortal reports Void and Bool, the runtime's immortal singletons: a value of either owns no count, so it is never
// a reference anyone still owns.
func Immortal(t sem.TypeID) bool { return t == sem.TyUnit || t == sem.TyBool }
