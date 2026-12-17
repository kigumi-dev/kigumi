package sem_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestImportsCannotShadowEntryNames(t *testing.T) {
	for _, name := range []string{"print", "eprint", "host"} {
		for _, imp := range []string{
			fmt.Sprintf("import %s from lib", name),
			fmt.Sprintf("import {value as %s} from lib", name),
		} {
			res := checkDiagnosticPackages(t, "pub const value: Int = 1", imp+"\nfn f() {}")
			if !strings.Contains(res.Render(), "E256") {
				t.Fatalf("entry name import accepted:\n%s\n%s", imp, res.Render())
			}
		}
	}
	res := checkDiagnosticPackages(t, "pub fn print() {}", "import lib from lib\nfn f() { lib.print() }")
	if res.HasErrors() {
		t.Fatalf("entry-only name rejected in a library:\n%s", res.Render())
	}
}

func TestVariantCollisionsCoverAllBindings(t *testing.T) {
	for _, source := range []string{
		"type R = Send | Other",
		"type R = panic | Other",
		"static Value: Int = 1\ntype R = Value | Other",
		"context Value: Int\ntype R = Value | Other",
		"import Value from std/math\ntype R = Value | Other",
	} {
		res := checkArgon(t, source)
		if !strings.Contains(res.Render(), "E255") {
			t.Errorf("variant collision accepted:\n%s\n%s", source, res.Render())
		}
	}
}

func TestEntryVariantCollisionReportedOnce(t *testing.T) {
	for _, name := range []string{"print", "eprint", "host"} {
		res := checkDiagnosticPackages(t, "", "type R = "+name+" | Other")
		if out := res.Render(); strings.Count(out, "error[") != 1 || !strings.Contains(out, "error[E256]") {
			t.Fatalf("expected one entry collision:\n%s", out)
		}
	}
}
