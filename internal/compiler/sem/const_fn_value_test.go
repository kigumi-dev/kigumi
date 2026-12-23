package sem_test

import (
	"strings"
	"testing"
)

func TestConstFunctionValueAllocatesBySummary(t *testing.T) {
	src := `fn size[const N: usize]() -> usize { N }
fn bound() -> fn() -> usize { size[3] }
fn main() { let f = bound(); let _ = f() }
`
	res := checkBlocking(t, "", src)
	if res.HasErrors() {
		t.Fatalf("unexpected errors:\n%s", res.Render())
	}
	if res.Summary(res.PackageMember(res.PackageByPath("main"), "bound")).Noalloc {
		t.Fatal("binding hidden arguments into a function value allocates, yet the summary says it does not")
	}
}

func TestConstRequirementMethodValueStaysRejected(t *testing.T) {
	for _, expression := range []string{"value.size", "value.size[3]"} {
		t.Run(expression, func(t *testing.T) {
			src := "interface Size { fn size[const N: usize](self) -> usize }\nfn bind[T: Size](value: T) { let f: fn() -> usize = " + expression + " }\n"
			out := checkBlocking(t, "", src).Render()
			if !strings.Contains(out, "error[E1731]") || !strings.Contains(out, "interface requirement `size`") || strings.Contains(out, "E614") {
				t.Fatalf("missing requirement binding diagnostic:\n%s", out)
			}
		})
	}
}
