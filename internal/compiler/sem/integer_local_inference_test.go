package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
)

func localTypeOf(r *sem.Result, name string) (sem.TypeID, bool) {
	for i := 1; i < len(r.Entities); i++ {
		e := r.Entities[i]
		if e.Kind == sem.EntLocal && e.Name == name && r.Packages[e.Pkg].Path == "main" {
			return e.Type, true
		}
	}
	return 0, false
}

func requireLocalType(t *testing.T, r *sem.Result, name string, want sem.TypeID) {
	t.Helper()
	got, ok := localTypeOf(r, name)
	if !ok {
		t.Fatalf("local `%s` not found", name)
	}
	if got != want {
		t.Fatalf("local `%s` has type %s, want %s", name, r.TypeString(got), r.TypeString(want))
	}
}

func requireCleanSource(t *testing.T, src string) *sem.Result {
	t.Helper()
	r := checkArgon(t, src)
	if r.HasErrors() {
		t.Fatalf("unexpected errors:\n%s", r.Render())
	}
	return r
}

func TestIntegerLocalInferenceValidUses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		src   string
		local string
		want  sem.TypeID
	}{
		{
			name:  "loop",
			src:   "fn loop(xs: &Array[Int]) { let mut i = 0\nfor i < xs.len() { _ = xs[i]; i = i + 1 } }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "index_only",
			src:   "fn index_only(xs: &Array[Int]) { let i = (0); _ = xs[i] }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "compare_only",
			src:   "fn compare_only(xs: &Array[Int]) { let i = 1; _ = xs.len() > i }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "typed_argument",
			src:   "fn take_usize(x: usize) {}\nfn typed_argument() { let i = 0; take_usize(i) }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "typed_return",
			src:   "fn typed_return() -> u8 { let i = 255; i }",
			local: "i",
			want:  sem.TyU8,
		},
		{
			name:  "reassignment",
			src:   "fn reassignment(xs: &Array[Int]) { let mut i = 0; i = xs.len(); _ = xs[i] }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "compound",
			src:   "fn compound(xs: &Array[Int]) { let mut i = 0; i += xs.len(); _ = xs[i] }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "alias",
			src:   "fn alias(xs: &Array[Int]) { let i = 0; let j = i; _ = xs[j]; _ = i < xs.len() }",
			local: "j",
			want:  sem.TyUsize,
		},
		{
			name:  "nested_block",
			src:   "fn nested_block(xs: &Array[Int]) { let i = 0; { _ = xs[i] } }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "capture",
			src:   "fn capture(xs: &Array[Int]) { let i = 0; let get = () => i; _ = xs[get()] }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "lambda_local",
			src:   "fn lambda_local() { let f = () => { let k = 0; _ = Array.of(1)[k]; k }; _ = f }",
			local: "k",
			want:  sem.TyUsize,
		},
		{
			name:  "generic_forwarding",
			src:   "fn id[T](x: T) -> T { x }\nfn generic_forwarding(xs: &Array[Int]) { let i = 0; let j = id(i); _ = xs[j]; _ = xs[i] }",
			local: "j",
			want:  sem.TyUsize,
		},
		{
			name:  "method_value",
			src:   "fn method_value() { let arr = Array.of(1, 2, 3); let i = 0; let get = arr.get; _ = get(i) }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "overload_before",
			src:   "fn pick(x: Int) -> Int { 1 }\nfn pick(x: usize) -> usize { 2 }\nfn overload_before(xs: &Array[Int]) { let i = 0; let a = pick(i); _ = xs[i]; let b: usize = a; _ = b }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "overload_after",
			src:   "fn pick(x: Int) -> Int { 1 }\nfn pick(x: usize) -> usize { 2 }\nfn overload_after(xs: &Array[Int]) { let i = 0; _ = xs[i]; let a = pick(i); let b: usize = a; _ = b }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "overload_default",
			src:   "fn pick(x: Int) -> Int { 1 }\nfn pick(x: usize) -> usize { 2 }\nfn overload_default() { let i = 0; let a = pick(i); let b: Int = a; _ = b }",
			local: "i",
			want:  sem.TyI64,
		},
		{
			name:  "generic_overload_before",
			src:   "fn gen[T](x: T) -> Int { 10 }\nfn gen(x: Int) -> Int { 20 }\nfn generic_overload_before(xs: &Array[Int]) { let i = 0; let a = gen(i); _ = xs[i]; let b: Int = a; _ = b }",
			local: "i",
			want:  sem.TyUsize,
		},
		{
			name:  "generic_overload_default",
			src:   "fn gen[T](x: T) -> Int { 10 }\nfn gen(x: Int) -> Int { 20 }\nfn generic_overload_default() { let i = 0; let a = gen(i); let b: Int = a; _ = b }",
			local: "i",
			want:  sem.TyI64,
		},
		{
			name:  "u8_bounds",
			src:   "fn take_u8(x: u8) {}\nfn take_i8(x: i8) {}\nfn u8_bounds() { let a = 255; take_u8(a); let b = 0; take_u8(b); let c = -128; take_i8(c); let d = 127; take_i8(d) }",
			local: "a",
			want:  sem.TyU8,
		},
		{
			name:  "explicit_annotations",
			src:   "fn explicit(xs: &Array[Int]) { let a: Int = 0; let b: usize = 1; let c: u8 = 2; _ = a + 1; _ = xs[b]; _ = c.toInt() }",
			local: "a",
			want:  sem.TyI64,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := requireCleanSource(t, tc.src)
			requireLocalType(t, r, tc.local, tc.want)
		})
	}
}

func TestIntegerLocalInferenceDepthAndAlias(t *testing.T) {
	t.Parallel()
	r := requireCleanSource(t, "fn alias(xs: &Array[Int]) { let i = 0; let j = i; _ = xs[j] }\nfn capture(xs: &Array[Int]) { let i = 0; let get = () => i; _ = xs[get()] }")
	var aliases []sem.TypeID
	for i := 1; i < len(r.Entities); i++ {
		e := r.Entities[i]
		if e.Kind == sem.EntLocal && r.Packages[e.Pkg].Path == "main" && (e.Name == "i" || e.Name == "j") {
			aliases = append(aliases, e.Type)
		}
	}
	if len(aliases) == 0 {
		t.Fatal("no locals found")
	}
	for _, ty := range aliases {
		if ty != sem.TyUsize {
			t.Fatalf("inferred local type %s, want usize", r.TypeString(ty))
		}
	}
}

func TestIntegerLocalInferenceConflicts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "index_after_u8",
			src:  "fn take_u8(x: u8) {}\nfn conflict(xs: &Array[Int]) { let i = 0; take_u8(i); _ = xs[i] }",
			want: []string{"error[E615]", "was inferred as `u8`"},
		},
		{
			name: "different_annotations",
			src:  "fn conflict() { let i = 0; let a: u8 = i; let b: u16 = i; _ = a; _ = b }",
			want: []string{"error[E400]"},
		},
		{
			name: "u8_upper",
			src:  "fn take_u8(x: u8) {}\nfn conflict() { let i = 256; take_u8(i) }",
			want: []string{"error[E402]", "`256` does not fit `u8`"},
		},
		{
			name: "i8_lower",
			src:  "fn take_i8(x: i8) {}\nfn conflict() { let i = -129; take_i8(i) }",
			want: []string{"error[E402]", "`-129` does not fit `i8`"},
		},
		{
			name: "negative_unsigned",
			src:  "fn conflict(xs: &Array[Int]) { let i = -1; _ = xs[i] }",
			want: []string{"error[E402]", "`-1` does not fit `usize`"},
		},
		{
			name: "negative_assigned_unsigned",
			src:  "fn conflict(xs: &Array[Int]) { let mut i = 0; i = -1; _ = xs[i] }",
			want: []string{"error[E402]", "`-1` does not fit `usize`"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := checkArgon(t, tc.src)
			out := r.Render()
			if !r.HasErrors() {
				t.Fatalf("expected an error:\n%s", out)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Fatalf("missing %q:\n%s", w, out)
				}
			}
		})
	}
}

func TestIntegerLocalInferenceTaskSummaryIsolation(t *testing.T) {
	t.Parallel()
	const header = `import sync from std/sync
import task from std/task
async fn leaf() -> Int { 1 }
fn hide[T: Send](x: T) { let _ = sync.Mutex.new(x) }
`
	safe := requireCleanSource(t, header+"fn safe_helper(xs: &Array[Int]) { let i = 0; hide(i); _ = xs[i] }")
	requireLocalType(t, safe, "i", sem.TyUsize)

	bad := checkArgon(t, header+"fn safe_helper(xs: &Array[Int]) { let i = 0; hide(i); _ = xs[i] }\nasync fn bad_helper() -> Int { hide(task.spawn(leaf())); 0 }")
	out := bad.Render()
	if !strings.Contains(out, "error[E2204]") {
		t.Fatalf("task instantiation through the shared helper was not rejected:\n%s", out)
	}
	if n := strings.Count(out, "error[E2204]"); n != 1 {
		t.Fatalf("expected one E2204, got %d:\n%s", n, out)
	}
}
