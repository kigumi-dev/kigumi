package sem_test

import (
	"strings"
	"testing"
)

func TestUnsupportedDeclarationAttributes(t *testing.T) {
	for _, tc := range []struct{ name, src, code string }{
		{"static_guarantee", "@unsafeGuarantee(Send)\nstatic value: Int = 1", "E1072"},
		{"context_guarantee", "@unsafeGuarantee(Send)\ncontext value: Int", "E1072"},
		{"context_impl", "@impl(Copy)\ncontext value: Int", "E210"},
		{"context_schema", "@schema\ncontext value: Int", "E1350"},
		{"interface_unknown", "interface I { @bogus\nfn f(self) }", "E209"},
		{"interface_impl", "interface I { @impl(Copy)\nfn f(self) }", "E210"},
		{"interface_provides", "context value: Int\ninterface I { @provides(value)\nfn f(self) }", "E1359"},
		{"interface_parameter", "interface I { fn f(self, @blocking value: Int) }", "E2340"},
		{"alias_provides", "context value: Int\n@provides(value)\ntype A = alias Int", "E1359"},
		{"function_provides", "context value: Int\n@provides(value)\nfn f() {}", "E1359"},
		{"interface_schema", "@schema\ninterface I { fn f(self) }", "E1350"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := checkArgon(t, tc.src)
			if !strings.Contains(r.Render(), "error["+tc.code+"]") {
				t.Fatalf("want %s:\n%s", tc.code, r.Render())
			}
		})
	}
}

func TestVariantPayloadNames(t *testing.T) {
	for _, tc := range []struct {
		src string
		bad bool
	}{
		{"type T = V(a: Int, a: String)", true},
		{"type T = V(a: Int, b: String)", false},
		{"type T = V(Int, String)", false},
	} {
		r := checkArgon(t, tc.src)
		if tc.bad && !strings.Contains(r.Render(), "error[E222]") || !tc.bad && r.HasErrors() {
			t.Fatalf("%s:\n%s", tc.src, r.Render())
		}
	}
}
