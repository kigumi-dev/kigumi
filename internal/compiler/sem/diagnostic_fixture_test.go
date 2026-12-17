package sem_test

import (
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

func checkDiagnosticPackages(t *testing.T, library, source string) *sem.Result {
	t.Helper()
	lib := syntax.Parse(token.NewFile("lib/lib.kg", []byte(library)))
	entry := syntax.Parse(token.NewFile("main/main.kg", []byte(source)))
	if lib.HasErrors() || entry.HasErrors() {
		t.Fatalf("invalid test source:\n%s\n%s", lib.Dump(), entry.Dump())
	}
	packages := append(semfixture.LoadStd(t, "../../../std"),
		&sem.Package{Path: "lib", Files: []*syntax.Tree{lib}},
		&sem.Package{Path: "main", Entry: entry, Files: []*syntax.Tree{entry}})
	return sem.CheckWith(&sem.Module{Packages: packages}, schema.GenerateDerive)
}
