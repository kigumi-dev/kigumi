package ops_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/mir/ops"
)

func TestParseStdOpRegistryRejects(t *testing.T) {
	cases := []struct{ name, text, want string }{
		{"id gap", "op 0 A primitive () -> unit\nop 2 B primitive () -> unit\n", "consecutive"},
		{"id out of order", "op 1 A primitive () -> unit\n", "consecutive"},
		{"duplicate name", "op 0 A primitive () -> unit\nop 1 A primitive () -> unit\n", "twice"},
		{"unknown kind", "op 0 A hosted () -> unit\n", "neither primitive nor provider"},
		{"unknown class", "op 0 A primitive (widget) -> unit\n", "unknown class"},
		{"missing result", "op 0 A primitive (int)\n", "->"},
		{"unknown capability", "op 0 A primitive () -> unit\ncap host.warp\n", "vocabulary"},
		{"key claimed twice", "op 0 A primitive () -> unit\nkey x.y\nop 1 B primitive () -> unit\nkey x.y\n", "claimed by both"},
		{"key without op", "key x.y\n", "needs an op"},
		{"unknown directive", "frob 1\n", "unknown directive"},
		{"unknown direct", "op 0 A primitive () -> unit\ndirect Bogus\n", "not a direct primitive"},
		{"bad callback", "op 0 A primitive () -> unit\ncallback x\n", "argument index"},
		{"scalar-box arity", "op 0 A primitive (named) -> any\nscalar-box 0\n", "type-argument index"},
		{"scalar-box negative", "op 0 A primitive (named) -> any\nscalar-box 0 -1\n", "non-negative"},
		{"scalar-box noninteger", "op 0 A primitive (named) -> any\nscalar-box x 0\n", "non-negative"},
		{"scalar-box argument", "op 0 A primitive (named) -> any\nscalar-box 1 0\n", "named argument"},
		{"scalar-box class", "op 0 A primitive (int) -> int\nscalar-box 0 0\n", "named argument"},
		{"scalar-box duplicate", "op 0 A primitive (named) -> any\nscalar-box 0 0\nscalar-box 0 0\n", "twice"},
		{"scalar-box retired", "op 0 A retired\nscalar-box 0 0\n", "retired"},
		{"retired with attributes", "op 0 A retired\nkey x.y\n", "retired"},
		{"retired with descriptor", "op 0 A retired () -> unit\n", "retired"},
		{"builtin flag", "builtin print (string) -> unit nope\n", "unknown flag"},
		{"builtin min", "builtin print (string) -> unit min=2\n", "exceeds"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ops.ParseStdOpRegistry(c.text)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error mentioning %q", err, c.want)
			}
		})
	}
}

func TestStdOpScalarBoxSource(t *testing.T) {
	text := "op 0 A primitive (named) -> any\nscalar-box 0 0\n"
	reg, err := ops.ParseStdOpRegistry(text)
	if err != nil {
		t.Fatal(err)
	}
	if src := reg.Ops[0].ScalarBox; src == nil || src.Argument != 0 || src.TypeArg != 0 {
		t.Fatalf("scalar box source = %+v", src)
	}
	if !strings.Contains(reg.Canonical(), "scalar-box 0 0\n") {
		t.Fatal("canonical registry lost the scalar-box contract")
	}
	other, err := ops.ParseStdOpRegistry(strings.Replace(text, "scalar-box 0 0", "scalar-box 0 1", 1))
	if err != nil || reg.Canonical() == other.Canonical() {
		t.Fatal("changing the scalar-box type argument did not change the contract")
	}
	for _, op := range ops.Registry.Ops {
		if strings.HasPrefix(op.Name, "UCELL_ATOMIC_") && (op.ScalarBox == nil || op.ScalarBox.Argument != 0 || op.ScalarBox.TypeArg != 0) {
			t.Errorf("%s has no content-box contract", op.Name)
		}
	}
}

func TestStdOpRegistryRoundTrip(t *testing.T) {
	reg, err := ops.ParseStdOpRegistry("op 0 A primitive (int, string|bytes) -> option\ncap host.files\nkey a.b\nsuffix c\nprefix d.\ndirect Len\nelem\ncallback 2\nbuiltin x (any, int) -> int min=1 iter vm native=inline\n")
	if err != nil {
		t.Fatal(err)
	}
	op := reg.Ops[0]
	if op.Name != "A" || op.Cap != ops.CapHostFiles || len(op.Keys) != 1 || len(op.Suffixes) != 1 || len(op.Prefixes) != 1 {
		t.Fatalf("parsed op = %+v", op)
	}
	if got := op.Desc.Args[1].String(); got != "string|bytes" {
		t.Errorf("class set prints as %q", got)
	}
	if op.Direct != "Len" || !op.Elem || op.Callback != 2 {
		t.Fatalf("parsed attributes = %+v", op)
	}
	b := reg.Builtins[0]
	if b.Min != 1 || !b.Iter || !b.VM || b.Native != ops.NativeInline || len(b.Args) != 2 {
		t.Fatalf("parsed builtin = %+v", b)
	}
}

func TestRetiredOpKeepsItsIdAndResolvesNothing(t *testing.T) {
	reg, err := ops.ParseStdOpRegistry("op 0 A retired\nop 1 B primitive () -> unit\nkey b\n")
	if err != nil {
		t.Fatal(err)
	}
	if !reg.Ops[0].Retired || reg.Ops[1].Retired || reg.Ops[1].ID != 1 || len(reg.Ops[0].Keys) != 0 {
		t.Fatalf("parsed ops = %+v", reg.Ops)
	}
	if got := reg.Canonical(); !strings.Contains(got, "op 0 A retired\n") {
		t.Errorf("canonical form drops the retired row: %q", got)
	}
}

func TestRegistryAttributesMatchTheirUses(t *testing.T) {
	want := map[string]bool{"ARRAY_GET": true, "ARRAY_FIRST": true, "ARRAY_LAST": true}
	for _, op := range ops.Registry.Ops {
		if op.Elem != want[op.Name] {
			t.Errorf("op %s: elem = %v", op.Name, op.Elem)
		}
		if got := op.Callback; got != wantCallback(op) {
			t.Errorf("op %s: callback = %d, want %d", op.Name, got, wantCallback(op))
		}
	}
}

// wantCallback is the index of the op's fn argument; the blocking pool and the driver keep their closure instead of calling it.
func wantCallback(op ops.StdOpEntry) int {
	if op.Name == "BLOCKING_POOL_RUN" || op.Name == "EXECUTOR_DRIVER" || op.Retired {
		return -1
	}
	for i, a := range op.Desc.Args {
		if a == 1<<ops.ClassFn {
			return i
		}
	}
	return -1
}

func TestRegistryIdsFollowNames(t *testing.T) {
	for i, op := range ops.Registry.Ops {
		if op.ID != i || ops.StdOpNames[i] != op.Name {
			t.Errorf("op %s: id %d at position %d", op.Name, op.ID, i)
		}
		id, ok := ops.StdOpIdOf(op.Name)
		if !ok || int(id) != i {
			t.Errorf("StdOpIdOf(%s) = %d, %v; want %d", op.Name, id, ok, i)
		}
	}
}
