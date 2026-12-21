package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/contract/schema"
)

func TestNestedGenericFieldsDeriveEqAndHash(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"option", "type Holder[T] = { value Option[T] }\nlet a = Holder { value: Some(1) }\nlet e = a == a\nlet h = hash(&a) == hash(&a)\n"},
		{"inner", "type Inner[T] = { value T }\ntype Outer[T] = { value Inner[T] }\nlet a = Outer { value: Inner { value: 1 } }\nlet e = a == a\nlet h = hash(&a) == hash(&a)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := sem.CheckWith(buildModule(t, fixture{sections: []section{{name: "src", body: tc.src}}}), schema.GenerateDerive)
			if res.HasErrors() {
				t.Fatalf("valid generic derivation failed:\n%s", res.Render())
			}
			if len(res.DeriveRequests()) == 0 {
				t.Fatal("expected derived protocol methods")
			}
		})
	}
	bad := "type Bad = resource { value Int }\ntype Holder = { value Option[Bad] }\nlet a = Holder { value: Some(Bad { value: 1 }) }\nlet e = a == a\n"
	res := sem.CheckWith(buildModule(t, fixture{sections: []section{{name: "src", body: bad}}}), schema.GenerateDerive)
	if out := res.Render(); !res.HasErrors() || !strings.Contains(out, "E964") {
		t.Fatalf("concrete nonconforming field was accepted:\n%s", out)
	}
}
