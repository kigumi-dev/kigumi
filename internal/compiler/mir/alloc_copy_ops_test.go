package mir

import (
	"testing"

	opdef "kigumi/internal/compiler/mir/ops"
)

// An op the registry marks `alloc copy` must be one whose copy the planner charges per type.
func TestAllocCopyOpsAreCharged(t *testing.T) {
	for _, op := range opdef.Registry.Ops {
		if op.Alloc == opdef.AllocCopy && !elemOps[op.Name] && !contentOps[op.Name] {
			t.Errorf("op %s is marked alloc copy, but the planner charges no copy for it", op.Name)
		}
	}
}
