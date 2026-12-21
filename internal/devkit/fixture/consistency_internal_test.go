package fixture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsistencyRejectsOverlappingModeAndSkip(t *testing.T) {
	root := t.TempDir()
	for _, kind := range Kinds {
		if err := os.MkdirAll(filepath.Join(root, "testdata", kind), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "testdata", "run", "group", "a.txtar")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("// fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manifest{
		Schema:  SchemaVersion,
		Reasons: Reasons,
		Fixtures: []Fixture{{
			ID:    "run/a",
			Kind:  "run",
			Group: "group",
			Stage: "run",
			Path:  "testdata/run/group/a.txtar",
			Mode:  []string{"vm", "native"},
			Skip:  map[string]string{"native": "bogus"},
		}},
	}
	var got []string
	for _, err := range Consistency(root, m) {
		got = append(got, err.Error())
	}
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, "both mode and skip") {
		t.Errorf("Consistency did not report the mode/skip conflict:\n%s", joined)
	}
	if !strings.Contains(joined, "not in the reason catalog") {
		t.Errorf("Consistency did not report the unknown skip reason:\n%s", joined)
	}
}
