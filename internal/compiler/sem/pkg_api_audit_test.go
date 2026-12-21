package sem_test

import (
	"encoding/json"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

func TestPackageAPITracksFieldMutabilityTypeOriginAndParamNames(t *testing.T) {
	t.Parallel()
	plainField := "pub type Box = {\n    pub value Int\n}\n"
	mutField := "pub type Box = {\n    pub mut value Int\n}\n"
	if libAPI(t, plainField) == libAPI(t, mutField) {
		t.Fatal("removing public field `mut` did not move the API")
	}
	plainParam := "pub interface Service {\n    fn run(value: Int) -> Int\n}\n"
	renamedParam := "pub interface Service {\n    fn run(amount: Int) -> Int\n}\n"
	if libAPI(t, plainParam) == libAPI(t, renamedParam) {
		t.Fatal("renaming an interface requirement parameter did not move the API")
	}

	apiFor := func(importPath string) string {
		pkgs := append(semfixture.LoadStd(t, "../../../std"),
			&sem.Package{Path: "a", Files: []*syntax.Tree{syntax.Parse(token.NewFile("a/a.kg", []byte("pub type Item = { pub v Int }\n")))}},
			&sem.Package{Path: "b", Files: []*syntax.Tree{syntax.Parse(token.NewFile("b/b.kg", []byte("pub type Item = { pub v Int }\n")))}},
			&sem.Package{Path: "lib", Files: []*syntax.Tree{syntax.Parse(token.NewFile("lib/lib.kg", []byte("import {Item} from "+importPath+"\npub fn make(x: Item) -> Item { x }\n")))}},
		)
		res := sem.CheckWith(&sem.Module{Packages: pkgs}, schema.GenerateDerive)
		if res.HasErrors() {
			t.Fatalf("fixture does not check:\n%s", res.Render())
		}
		api, ok := res.PackageAPIOf("lib")
		if !ok {
			t.Fatal("no lib package")
		}
		b, err := json.Marshal(api)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if apiFor("a") == apiFor("b") {
		t.Fatal("same-named types from different packages shared an API spelling")
	}
}
