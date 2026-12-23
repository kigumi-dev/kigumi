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
		{"alloc_on_bodied_fn", "@alloc(none)\nfn f() {}", "E2347"},
		{"alloc_bad_argument", "extern(C) {\n    @alloc(may)\n    fn f()\n}", "E2348"},
		{"alloc_without_argument", "extern(C) {\n    @alloc\n    fn f()\n}", "E2348"},
		{"alloc_on_export_block", "@alloc(none)\nexport(C) {\n    pub fn f() {}\n}", "E2349"},
		{"blocking_on_export_block", "@blocking\nexport(C) {\n    pub fn f() {}\n}", "E2349"},
		{"unknown_block_attribute", "@bogus\nextern(C) {\n    fn f()\n}", "E2349"},
		{"valid_attribute_on_extern_block", "@json.name(\"x\")\nextern(C) {\n    fn f()\n}", "E2349"},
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
