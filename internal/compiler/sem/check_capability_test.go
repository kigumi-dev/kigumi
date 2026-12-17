package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

// This package cannot import MIR to build a CapabilityUse, so the test builds one directly.
func TestCheckCapabilityProvisionReportsE1370(t *testing.T) {
	t.Parallel()
	main := &sem.Package{Path: "main"}
	main.Entry = syntax.Parse(token.NewFile("main/main.kg", []byte("let n = 1\n")))
	main.Files = []*syntax.Tree{main.Entry}
	res := sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), main)}, schema.GenerateDerive)
	if res.HasErrors() {
		t.Fatalf("check errors:\n%s", res.Render())
	}
	var file sem.FileID
	for i := range res.Files {
		if res.Files[i].Tree == main.Entry {
			file = sem.FileID(i)
		}
	}
	res.CheckCapabilityProvision([]sem.CapabilityUse{{
		Op:         "HOST_SHELL",
		Capability: "host.shell",
		Reason:     "no operating system",
		File:       file,
		Node:       main.Entry.Root,
		Path:       []string{"main", "run", "HOST_SHELL"},
	}})
	if !res.HasErrors() {
		t.Fatal("expected CheckCapabilityProvision to report an error")
	}
	out := res.Render()
	if !strings.Contains(out, "E1370") || !strings.Contains(out, "HOST_SHELL") || !strings.Contains(out, "host.shell") || !strings.Contains(out, "no operating system") || !strings.Contains(out, "main -> run -> HOST_SHELL") {
		t.Fatalf("expected E1370 naming HOST_SHELL and its path, got:\n%s", out)
	}
}
