package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/contract/schema"
)

func TestOverloadProviderGuidance(t *testing.T) {
	fx := parseFixture(t, semFixture(t, "method_visibility_import_ambiguous"))
	res := sem.CheckWith(buildModule(t, fx), schema.GenerateDerive)
	count := 0
	for _, f := range res.Files {
		for _, d := range f.Diags {
			if d.Code != "E503" {
				continue
			}
			count++
			if len(d.Notes) != 2 || strings.Contains(strings.Join(d.Help, " "), "annotate the arguments") {
				t.Errorf("zero-argument ambiguity needs provider guidance: %#v", d)
			}
			for i, provider := range []string{"std/pa", "std/pb"} {
				if i >= len(d.Notes) || !strings.Contains(d.Notes[i].Msg, provider) || res.Source(d.Notes[i].Loc.Source) == nil || !strings.HasPrefix(res.Source(d.Notes[i].Loc.Source).Name, provider+"/") {
					t.Errorf("missing %s declaration location: %#v", provider, d.Notes)
				}
			}
		}
	}
	if count != 2 {
		t.Fatalf("E503 count = %d, want 2:\n%s", count, res.Render())
	}
}

func TestOverloadGuidanceWithinPackage(t *testing.T) {
	fx := parseFixture(t, semFixture(t, "overload_err"))
	res := sem.CheckWith(buildModule(t, fx), schema.GenerateDerive)
	for _, f := range res.Files {
		for _, d := range f.Diags {
			if d.Code != "E503" {
				continue
			}
			help := strings.Join(d.Help, " ")
			if len(d.Notes) != 2 || !strings.Contains(help, "annotate the arguments") || !strings.Contains(help, "distinct names") || strings.Contains(help, "import") {
				t.Fatalf("same-package overloads need declaration guidance: %#v", d)
			}
			return
		}
	}
	t.Fatalf("missing overload diagnostic:\n%s", res.Render())
}
