package driver_test

import (
	"strings"
	"testing"
)

// TestUnitCheckSeesCrossPackageCSymbolConflict: E2218 is a whole-module rule, so a unit that re-checks one package must not lose a
// duplicate C name it can only see in a package it replays from a clean record.
func TestUnitCheckSeesCrossPackageCSymbolConflict(t *testing.T) {
	t.Parallel()
	root, cache := t.TempDir(), t.TempDir()
	files := map[string]string{
		"mod.kg":          "Module {\n    name: \"csym\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"alpha/alpha.kg":  "export(C) {\n    @linkName(\"probe_shared\")\n    pub fn a() -> Int {\n        1\n    }\n}\n",
		"beta/beta.kg":    "export(C) {\n    @linkName(\"probe_beta\")\n    pub fn b() -> Int {\n        2\n    }\n}\n",
		"cmd/app/main.kg": "import alpha from csym/alpha\nimport beta from csym/beta\n\nprint \"${alpha.a() + beta.b()}\"\n",
	}
	writeGraph(t, root, files)
	if _, got, failed := unitCheck(t, root, cache, "cmd/app/main.kg"); got != "" || failed {
		t.Fatalf("distinct C names must check clean, got %q (errors=%v)", got, failed)
	}
	// Only beta's source changes: its public API stays the same, so every dependant replays from its record.
	writeGraph(t, root, map[string]string{"beta/beta.kg": "export(C) {\n    @linkName(\"probe_shared\")\n    pub fn b() -> Int {\n        2\n    }\n}\n"})
	_, got, failed := unitCheck(t, root, cache, "cmd/app/main.kg")
	if !failed || !strings.Contains(got, "E2218") {
		t.Fatalf("a duplicate C symbol across two packages must fail the unit check, got %q (errors=%v)", got, failed)
	}
	want, wantFailed := wholeCheck(t, root, "cmd/app/main.kg")
	if got != want || failed != wantFailed {
		t.Fatalf("unit check differs from the whole check\n--- unit (errors=%v)\n%s--- whole (errors=%v)\n%s", failed, got, wantFailed, want)
	}
}

func TestCSymbolConflictsIncludeStatics(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeGraph(t, root, map[string]string{
		"mod.kg":          "Module {\n    name: \"csym\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"alpha/alpha.kg":  "export(C) {\n    @linkName(\"probe_static\")\n    static mut a: i32 = 0\n}\n",
		"beta/beta.kg":    "export(C) {\n    @linkName(\"probe_static\")\n    static mut b: i32 = 0\n}\n",
		"gamma/gamma.kg":  "extern(C) {\n    @linkName(\"probe_cross\")\n    static imported: i32\n}\n",
		"delta/delta.kg":  "export(C) {\n    @linkName(\"probe_cross\")\n    fn exported() -> Int {\n        1\n    }\n}\n",
		"cmd/app/main.kg": "import alpha from csym/alpha\nimport beta from csym/beta\nimport gamma from csym/gamma\nimport delta from csym/delta\n\nprint \"ok\"\n",
	})
	got, failed := wholeCheck(t, root, "cmd/app/main.kg")
	if !failed || !strings.Contains(got, "E2218") {
		t.Fatalf("duplicate static C names must report E2218, got %q (errors=%v)", got, failed)
	}
	for _, want := range []string{
		"the C symbol `probe_static` is exported more than once",
		"the C symbol `probe_cross` is declared with different C signatures",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
