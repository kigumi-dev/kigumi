package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/contract/schema"
)

func checkAuditSource(t *testing.T, src string) *sem.Result {
	t.Helper()
	return sem.CheckWith(buildModule(t, fixture{sections: []section{{name: "src", body: src}}}), schema.GenerateDerive)
}

func TestTypedFloatRemainderRejectsZeroDivisor(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"let":          "let x: f32 = 1.0 % 1e-50\n",
		"let_product":  "let x: f32 = 1.0 % (1e-30 * 1e-20)\n",
		"const":        "const X: f32 = 1.0 % 1e-50\n",
		"comptime":     "let x: f32 = comptime { 1.0 % 1e-50 }\n",
		"const_expr":   "const X: f32 = 1.0 % (1e-30 * 1e-20)\n",
		"literal_zero": "let x: f32 = 1.0 % 0.0\n",
	} {
		t.Run(name, func(t *testing.T) {
			out := checkAuditSource(t, src).Render()
			if !strings.Contains(out, "E240") && !strings.Contains(out, "E400") {
				t.Fatalf("expected a normal diagnostic, got:\n%s", out)
			}
		})
	}
	res := checkAuditSource(t, "fn f(a: f32, b: f32) -> f32 { a % b }\nfn main() { let x = f(1.0, 1e-50)\n print \"${x}\" }\n")
	if res.HasErrors() {
		t.Fatalf("runtime float remainder argument must check:\n%s", res.Render())
	}
}

func TestTypedSignedMinimumRemainderRejectsOverflow(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"i8":  "const MIN: i8 = -128\nconst NEG: i8 = -1\nconst R: i8 = MIN % NEG\n",
		"int": "const MIN: Int = -9223372036854775808\nconst NEG: Int = -1\nconst R: Int = MIN % NEG\n",
	} {
		t.Run(name, func(t *testing.T) {
			out := checkAuditSource(t, src).Render()
			if !strings.Contains(out, "E259") {
				t.Fatalf("expected E259 overflow diagnostic, got:\n%s", out)
			}
		})
	}
	ok := "const MIN: i8 = -128\nconst R: i8 = MIN % -2\nconst Q: i8 = 127 % -1\n"
	if res := checkAuditSource(t, ok); res.HasErrors() {
		t.Fatalf("non-overflowing signed remainder rejected:\n%s", res.Render())
	}
}
