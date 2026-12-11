package llgen

import (
	"strings"

	"kigumi/internal/compiler/sem"
)

// Only these sites make a FixedArray val: the constructors, the boxed fill and the raw box of a direct array.
func makesFixedArray(ir string, stdOps []string) bool {
	if strings.Contains(ir, "fixed.fill") {
		return true
	}
	for _, line := range strings.Split(ir, "\n") {
		if strings.Contains(line, "@rt_fixed") && !strings.HasPrefix(line, "declare") {
			return true
		}
	}
	for _, m := range stdOps {
		if strings.HasPrefix(m, "KIGUMI_OP_FIXED_") || m == "KIGUMI_OP_BYTES_TO_FIXED" {
			return true
		}
	}
	return false
}

// holdsFixedArray reports a value of type t that is a FixedArray, or a borrow of one, which the Array accessors do not handle in its raw form.
func (e *emitter) holdsFixedArray(t sem.TypeID) bool {
	for {
		n := e.r.Types.Node(t)
		if n.Kind != sem.KRef {
			break
		}
		t = n.Elem
	}
	return e.r.IsFixedArray(t)
}
