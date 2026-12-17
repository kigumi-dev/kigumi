package sem_test

import (
	"strings"
	"testing"
)

func TestSuggestionFixRechecks(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"type R = { pub count Int }\nfn f(r: R) -> Int { r.coun }",
		"type R = { pub count Int }\nfn f() -> R { R { coun: 1 } }",
		"type R = { pub value Int }\nfn R.count(self) -> Int { self.value }\nfn f(r: R) -> Int { r.coun() }",
		"type R = { pub value Int }\nfn R.count() -> Int { 1 }\nfn f() -> Int { R.coun() }",
	} {
		res := checkArgon(t, src)
		fixed := false
		for _, d := range res.DiagnosticsAll() {
			for _, fix := range d.Fixes {
				if fix.NewText != "count" {
					continue
				}
				span := fix.Loc.Span
				if got := src[span.Start:span.End]; got != "coun" {
					t.Fatalf("replacement covers %q, want only coun", got)
				}
				updated := src[:span.Start] + fix.NewText + src[span.End:]
				if checked := checkArgon(t, updated); checked.HasErrors() {
					t.Fatalf("fix does not check:\n%s\n%s", updated, checked.Render())
				}
				fixed = true
			}
		}
		if !fixed {
			t.Fatalf("no count fix for %q:\n%s", src, res.Render())
		}
	}
}

func TestSuggestionCandidatesMatchAccess(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"type R = Closed | Open\nfn f(r: R) { r.Close }",
		"type R = { pub count Int }\nfn f() { R.coun }",
		"type R = { pub value Int }\nfn R.count(self) -> Int { 1 }\nfn f() { R { coun: 1 } }",
		"type R = { pub value Int }\nfn R.count() -> Int { 1 }\nfn f(r: R) { r.coun() }",
		"type R = { pub value Int }\nfn R.count(self) -> Int { 1 }\nfn f() { R.coun() }",
	} {
		res := checkArgon(t, src)
		if !res.HasErrors() {
			t.Fatalf("invalid access accepted: %s", src)
		}
		if strings.Contains(res.Render(), "did you mean") {
			t.Errorf("inapplicable suggestion:\n%s", res.Render())
		}
	}
	res := checkDiagnosticPackages(t, "pub type R = { secret Int }\nfn R.count(self) -> Int { 1 }", "import lib from lib\nfn f(r: lib.R) { r.secre; r.coun() }")
	if !res.HasErrors() || strings.Contains(res.Render(), "did you mean") {
		t.Fatalf("private suggestion:\n%s", res.Render())
	}
}

func TestAssociatedVariantSuggestion(t *testing.T) {
	t.Parallel()
	res := checkArgon(t, "type R = Closed | Open\nfn f() -> R { R.Close }")
	if !strings.Contains(res.Render(), "did you mean `Closed`") {
		t.Fatalf("missing variant suggestion:\n%s", res.Render())
	}
}
