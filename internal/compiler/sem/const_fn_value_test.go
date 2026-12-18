package sem_test

import (
	"strings"
	"testing"
)

func TestConstFunctionValueRequiresAllocation(t *testing.T) {
	src := `fn size[const N: usize]() -> usize { N }
noalloc fn bound() -> fn() -> usize { size[3] }
fn main() { let f = bound(); let _ = f() }
`
	out := checkBlocking(t, "", src).Render()
	if !strings.Contains(out, "error[E1820]") || !strings.Contains(out, "binding hidden arguments of `size`") {
		t.Fatalf("missing binding allocation diagnostic:\n%s", out)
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
