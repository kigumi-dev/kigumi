package driver_test

import (
	"strings"
	"testing"

	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/policy"
)

func TestSummaryRender(t *testing.T) {
	t.Parallel()
	s := driver.Summary{
		Policy:       policy.Development(),
		Dependencies: []string{"greet v1.0.0"},
	}
	out := s.Render()
	for _, want := range []string{
		"policy: development\n",
		"dependencies: greet v1.0.0\n",
		"local overrides: none\n",
		"host inputs: none\n",
		"build isolation: trusted host (not sandboxed)\n",
		"reproducibility: not verified (pass --reproducible to verify)\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "hermetic") || strings.Contains(out, "sandbox)") && !strings.Contains(out, "not sandboxed") {
		t.Fatalf("summary must never claim hermetic/sandboxed isolation:\n%s", out)
	}

	rel := driver.Summary{Policy: policy.Release(), ReproducibleChecked: true, Reproducible: true}
	relOut := rel.Render()
	if !strings.Contains(relOut, "policy: release-v1\n") {
		t.Fatalf("missing release policy line:\n%s", relOut)
	}
	if !strings.Contains(relOut, "reproducibility: verified (two independent builds produced identical output)\n") {
		t.Fatalf("missing verified reproducibility line:\n%s", relOut)
	}
	if !strings.Contains(out, "derive generators: none\n") {
		t.Fatalf("missing empty derive generators line:\n%s", out)
	}
}

func TestSummaryRenderPretty(t *testing.T) {
	diag.UseColor(true)
	diag.UsePretty(true)
	defer func() {
		diag.UseColor(false)
		diag.UsePretty(false)
	}()
	s := driver.Summary{
		Policy:              policy.Release(),
		Dependencies:        []string{"greet v1.0.0"},
		ReproducibleChecked: true,
		Reproducible:        true,
	}
	out := s.Render()
	for _, want := range []string{
		diag.IconBuild,
		"╭─",
		"╰─",
		"│",
		"build summary",
		"policy:",
		"release-v1",
		"dependencies:",
		"greet v1.0.0",
		"reproducibility:",
		"verified (two independent builds produced identical output)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty summary lacks %q in:\n%s", want, out)
		}
	}
}

func TestSummaryRenderDeriveProvenance(t *testing.T) {
	t.Parallel()
	s := driver.Summary{
		Policy: policy.Development(),
		DeriveProvenance: []schema.GeneratedArtifact{
			{Generator: "derive:Eq", Origin: &schema.DeclRef{Name: "Point"}, ContentHash: "abcdef0123456789"},
		},
	}
	out := s.Render()
	if !strings.Contains(out, "derive generators: derive:Eq on Point (abcdef012345)\n") {
		t.Fatalf("missing derive provenance line:\n%s", out)
	}
}
