package sem_test

import (
	"testing"

	"kigumi/internal/compiler/sem"
)

func TestSharedReplaceFacts(t *testing.T) {
	r := checkOp(t, `import {Shared} from std/alloc
import {Mutex} from std/sync
fn shared(s: &Shared[Int], value: Int) -> Int { s.replace(value) }
fn mutex(m: &Mutex[Int], value: Int) -> Int { m.replace(value) }
`)
	for _, name := range []string{"shared", "mutex"} {
		if opFact(r, name, sem.FactAlloc) {
			t.Errorf("%s replacement must not allocate", name)
		}
		if !opFact(r, name, sem.FactPanic) {
			t.Errorf("%s replacement must retain its reentrancy check", name)
		}
	}
	if !opFact(r, "mutex", sem.FactSync) || !opFact(r, "mutex", sem.FactBlock) {
		t.Error("mutex replacement must retain synchronization and blocking effects")
	}
	if opFact(r, "shared", sem.FactSync) || opFact(r, "shared", sem.FactBlock) {
		t.Error("shared replacement must not introduce synchronization or blocking")
	}
}
