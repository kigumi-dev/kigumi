package llgen_test

import (
	"testing"

	midir "kigumi/internal/compiler/mir/ir"
)

func entropyMethod(t *testing.T, name string) (*midir.Func, func(midir.Inst) string) {
	t.Helper()
	prog := plannedProgram(t, "import entropy from std/entropy\nlet e = host.entropy()\nprint \"${e.bytes(4).unwrap().len()} ${e.u64().unwrap() >= 0}\"\n")
	for _, f := range prog.Funcs {
		if f.Ent != 0 && prog.R.Entity(f.Ent).Name == name && prog.R.Fn(f.Ent).Owner != 0 && prog.R.Entity(prog.R.Fn(f.Ent).Owner).Name == "Entropy" {
			return f, func(in midir.Inst) string { return prog.R.Entity(in.Ent).Name }
		}
	}
	t.Fatalf("no lowered Entropy.%s", name)
	return nil, nil
}

func TestEntropyScratchBufferErasedBeforeFree(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"bytes", "u64"} {
		body, callee := entropyMethod(t, name)
		erased, frees := 0, 0
		for _, blk := range body.Blocks {
			pending := false
			for _, in := range blk.Insts {
				if in.Op != midir.OpCall {
					continue
				}
				switch callee(in) {
				case "secureEraseRaw":
					pending = true
					erased++
				case "free":
					frees++
					if !pending {
						t.Errorf("%s: free of the scratch buffer without an erase before it in the same block", name)
					}
					pending = false
				}
			}
		}
		if frees < 1 || erased != frees {
			t.Errorf("%s: want an erase for each free, got %d erases and %d frees", name, erased, frees)
		}
	}
}

func TestEntropyU64BuildsNoBytes(t *testing.T) {
	t.Parallel()
	body, callee := entropyMethod(t, "u64")
	for _, blk := range body.Blocks {
		for _, in := range blk.Insts {
			if in.Op == midir.OpCall && (callee(in) == "bytesFrom" || callee(in) == "bytes") {
				t.Error("Entropy.u64 copies the random bytes into a Bytes, which nothing can erase")
			}
		}
	}
}
