package sem_test

import (
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

func TestPackageEntitiesGroupsInCreationOrder(t *testing.T) {
	t.Parallel()
	const lib = "pub fn first() -> Int {\n    1\n}\n\npub fn second() -> Int {\n    2\n}\n\nfn hidden() -> Int {\n    3\n}\n\npub const C: Int = 4\n"
	f := token.NewFile("lib/lib.kg", []byte(lib))
	pkgs := append(semfixture.LoadStd(t, "../../../std"), &sem.Package{Path: "lib", Files: []*syntax.Tree{syntax.Parse(f)}})
	res := sem.CheckWith(&sem.Module{Packages: pkgs}, schema.GenerateDerive)
	if res.HasErrors() {
		t.Fatalf("fixture does not check:\n%s", res.Render())
	}
	pkg := res.PackageByPath("lib")
	ids := res.PackageEntities(pkg)
	if len(ids) == 0 {
		t.Fatal("no entities indexed for lib")
	}
	seen := map[sem.EntityID]bool{}
	for i, id := range ids {
		if res.Entities[id].Pkg != pkg {
			t.Fatalf("entity %d has package %d, want %d", id, res.Entities[id].Pkg, pkg)
		}
		if i > 0 && id <= ids[i-1] {
			t.Fatalf("entity ids are not in creation order: %v", ids)
		}
		seen[id] = true
	}
	total := 0
	for id := 1; id < len(res.Entities); id++ {
		if res.Entities[id].Pkg == pkg {
			total++
			if !seen[sem.EntityID(id)] {
				t.Fatalf("entity %d is missing from the package index", id)
			}
		}
	}
	if len(ids) != total {
		t.Fatalf("index has %d entities, package has %d", len(ids), total)
	}
}
