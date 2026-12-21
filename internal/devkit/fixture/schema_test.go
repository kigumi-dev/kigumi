package fixture_test

import (
	"testing"

	"kigumi/internal/devkit/fixture"
)

func TestByIDIndexTracksLoadedManifest(t *testing.T) {
	m := &fixture.Manifest{Fixtures: []fixture.Fixture{
		{ID: "run/a"},
		{ID: "run/b"},
	}}
	a := m.ByID("run/a")
	if a != &m.Fixtures[0] {
		t.Fatalf("ByID(run/a) = %p, want &Fixtures[0] %p", a, &m.Fixtures[0])
	}
	if again := m.ByID("run/a"); again != a {
		t.Fatalf("ByID(run/a) returned %p then %p", a, again)
	}
	if m.ByID("run/missing") != nil {
		t.Fatal("ByID(missing) is non-nil")
	}

	m.Fixtures = append(m.Fixtures, fixture.Fixture{ID: "run/c"})
	if c := m.ByID("run/c"); c != &m.Fixtures[2] {
		t.Fatalf("ByID(run/c) after append = %p, want &Fixtures[2] %p", c, &m.Fixtures[2])
	}

	m.Fixtures[0].ID = "run/renamed"
	if got := m.ByID("run/renamed"); got != &m.Fixtures[0] {
		t.Fatalf("ByID(run/renamed) after rename = %p, want &Fixtures[0] %p", got, &m.Fixtures[0])
	}
}
