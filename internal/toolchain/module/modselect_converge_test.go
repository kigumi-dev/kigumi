package module_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
)

func putManifest(t *testing.T, name, version, rest string) {
	t.Helper()
	dir, err := module.CacheDir(testCompiler(), module.Require{Name: name, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "mod.kg"), manifest(name, rest), 0o644)
	os.WriteFile(filepath.Join(dir, module.OriginFileName), []byte("cafebabe\n"), 0o644)
}

// TestSelectVersionsOrderIndependent covers MOD-001: selection must not
// depend on the order the root lists its Requires in, and a module
// superseded before its manifest is read must not leak its own requires
// into the result.
func TestSelectVersionsOrderIndependent(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	putManifest(t, "p", "v1.0.0", "Require { name: \"m\", version: \"v1.1.0\" }\n")
	putManifest(t, "q", "v1.0.0", "Require { name: \"r\", version: \"v1.0.0\" }\n")
	putManifest(t, "r", "v1.0.0", "Require { name: \"m\", version: \"v1.9.0\" }\n")
	putManifest(t, "m", "v1.1.0", "Require { name: \"z/v3\", version: \"v3.0.0\" }\n")
	putManifest(t, "m", "v1.9.0", "")
	putManifest(t, "z/v3", "v3.0.0", "")

	pFirst := module.ModFile{Requires: []module.Require{
		{Name: "p", Version: "v1.0.0"},
		{Name: "q", Version: "v1.0.0"},
	}}
	qFirst := module.ModFile{Requires: []module.Require{
		{Name: "q", Version: "v1.0.0"},
		{Name: "p", Version: "v1.0.0"},
	}}

	selA, err := module.SelectVersions(testCompiler(), pFirst, module.Local{})
	if err != nil {
		t.Fatal(err)
	}
	selB, err := module.SelectVersions(testCompiler(), qFirst, module.Local{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(selA.Requires, selB.Requires) {
		t.Fatalf("selection depends on root order:\n p,q -> %+v\n q,p -> %+v", selA.Requires, selB.Requires)
	}
	if selA.Requires["m"].Version != "v1.9.0" {
		t.Fatalf("m should resolve to the newer v1.9.0, got %+v", selA.Requires["m"])
	}
	if _, ok := selA.Requires["z/v3"]; ok {
		t.Fatalf("z is only required by the superseded m v1.1.0 and must not survive: %+v", selA.Requires)
	}
}

// Two Requires for the same module at build-metadata-only-different tags
// (equal SemVer precedence, different literal string) must conflict, not
// silently pick whichever was discovered first: CacheDir keys off the
// literal tag, so the two can address different cache trees.
func TestSelectVersionsBuildMetadataConflict(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	root := module.ModFile{Requires: []module.Require{
		{Name: "b", Version: "v1.0.0+buildA"},
		{Name: "b", Version: "v1.0.0+buildB"},
	}}
	_, err := module.SelectVersions(testCompiler(), root, module.Local{})
	if err == nil || !strings.Contains(err.Error(), "v1.0.0+buildA") || !strings.Contains(err.Error(), "v1.0.0+buildB") {
		t.Fatalf("build-metadata-only-different tags should conflict, naming both: %v", err)
	}
}

// A range in a superseded version is not a constraint on the winner, and a
// local Replace applies to a dependency reached through another module.
func TestSelectVersionsIgnoresLoserRangesAndReplacesNested(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	putManifest(t, "b", "v1.4.0", "")
	putManifest(t, "b", "v1.9.0", "")
	putManifest(t, "a", "v1.0.0", "Require { name: \"b\", version: \"<1.5.0\" }\n")
	putManifest(t, "a", "v1.2.0", "Require { name: \"b\", version: \">=1.0.0\" }\n")
	putManifest(t, "c", "v1.0.0", "Require { name: \"a\", version: \"v1.2.0\" }\n")
	putManifest(t, "x", "v1.0.0", "Require { name: \"a\", version: \"v1.0.0\" }\n")
	root := module.ModFile{Requires: []module.Require{
		{Name: "x", Version: "v1.0.0"},
		{Name: "c", Version: "v1.0.0"},
	}}
	resolve := func(r module.Require) (module.Require, error) {
		if !r.IsRange() {
			return r, nil
		}
		if r.Range.String() == "<1.5.0" {
			t.Fatalf("resolved a range from the superseded a v1.0.0")
		}
		return r.WithVersion("v1.9.0"), nil
	}
	sel, err := module.SelectVersionsResolved(testCompiler(), root, module.Local{}, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if sel.Requires["a"].Version != "v1.2.0" || sel.Requires["b"].Version != "v1.9.0" {
		t.Fatalf("selection = %+v", sel.Requires)
	}

	localB := t.TempDir()
	if err := os.WriteFile(filepath.Join(localB, "mod.kg"), []byte(manifest("b", "")), 0o644); err != nil {
		t.Fatal(err)
	}
	rootA := module.ModFile{Requires: []module.Require{{Name: "a", Version: "v1.2.0"}}}
	local := module.Local{Replaces: map[string]string{"b": localB}}
	sel, err = module.SelectVersions(testCompiler(), rootA, local)
	if err != nil {
		t.Fatal(err)
	}
	if sel.Requires["b"].Version != "local" {
		t.Fatalf("nested replacement = %+v", sel.Requires)
	}
}

// A root request on a lower version must not be downgraded after a cycle
// upgrades it, or recomputation oscillates between the two selections.
func TestSelectVersionsConvergesAfterCycleUpgrade(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	putManifest(t, "alpha", "v1.0.0", "Require { name: \"beta\", version: \"v1.0.0\" }\n")
	putManifest(t, "alpha", "v1.1.0", "")
	putManifest(t, "beta", "v1.0.0", "Require { name: \"alpha\", version: \"v1.1.0\" }\n")
	root := module.ModFile{Requires: []module.Require{{Name: "alpha", Version: "v1.0.0"}}}
	for attempt := range 2 {
		sel, err := module.SelectVersions(testCompiler(), root, module.Local{})
		if err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		if sel.Requires["alpha"].Version != "v1.1.0" {
			t.Fatalf("attempt %d selected alpha=%+v", attempt, sel.Requires["alpha"])
		}
		if _, ok := sel.Requires["beta"]; ok {
			t.Fatalf("attempt %d kept beta from the superseded alpha manifest: %+v", attempt, sel.Requires)
		}
	}
}

func TestSelectVersionsPrunesSupersededOnlyDep(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	putManifest(t, "a", "v1.0.0", "Require { name: \"b\", version: \"v1.0.0\" }\n")
	putManifest(t, "a", "v1.1.0", "")
	putManifest(t, "b", "v1.0.0", "")
	putManifest(t, "c", "v1.0.0", "Require { name: \"a\", version: \"v1.1.0\" }\n")

	root := module.ModFile{Requires: []module.Require{
		{Name: "a", Version: "v1.0.0"},
		{Name: "c", Version: "v1.0.0"},
	}}
	sel, err := module.SelectVersions(testCompiler(), root, module.Local{})
	if err != nil {
		t.Fatal(err)
	}
	if sel.Requires["a"].Version != "v1.1.0" {
		t.Fatalf("a should converge to v1.1.0 (required by c): %+v", sel.Requires["a"])
	}
	if _, ok := sel.Requires["b"]; ok {
		t.Fatalf("b is required only by the superseded a v1.0.0 and must not survive: %+v", sel.Requires)
	}
}
