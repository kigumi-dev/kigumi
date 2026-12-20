package module_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
)

func TestSelectRootsSharesVersionsAndReachability(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	putManifest(t, "external", "v1.0.0", "Require { name: \"old-only\", version: \"v1.0.0\" }\n")
	putManifest(t, "external", "v1.2.0", "")
	roots := []module.SelectionRoot{
		{Directory: t.TempDir(), Manifest: module.ModFile{Name: "a", Requires: []module.Require{{Name: "external", Version: "v1.0.0"}}}},
		{Directory: t.TempDir(), Manifest: module.ModFile{Name: "b", Requires: []module.Require{{Name: "external", Version: "v1.2.0"}, {Name: "c", Version: lockCommit('a')}}}},
		{Directory: t.TempDir(), Manifest: module.ModFile{Name: "c"}},
	}
	first, err := module.SelectRoots(testCompiler(), roots, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Requires["external"].Version != "v1.2.0" {
		t.Fatal(first.Requires)
	}
	if got := first.Reachable["a"]; !reflect.DeepEqual(got, []string{"external"}) {
		t.Fatalf("a reaches %v", got)
	}
	if got := first.Reachable["b"]; !reflect.DeepEqual(got, []string{"c", "external"}) {
		t.Fatalf("b reaches %v", got)
	}
	if first.Sources["c"].Kind != "member" || first.Requires["c"].Version != "workspace" {
		t.Fatal(first.Sources, first.Requires)
	}
	slices.Reverse(roots)
	second, err := module.SelectRoots(testCompiler(), roots, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("root traversal changed result:\n%+v\n%+v", first, second)
	}
}

func TestSelectRootsMemberAliasesAndCycles(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a := module.SelectionRoot{Directory: t.TempDir(), Manifest: module.ModFile{Name: "a"}}
	b := module.SelectionRoot{Directory: t.TempDir(), Manifest: module.ModFile{Name: "b"}}
	a.Manifest.Requires = []module.Require{{Name: "b", Alias: "other", Version: lockCommit('a')}, {Name: "b", Version: "v1.0.0"}}
	sel, err := module.SelectRoots(testCompiler(), []module.SelectionRoot{a, b}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sel.Sources["other"].Member != "b" || len(sel.Reachable["a"]) != 2 {
		t.Fatal(sel)
	}
	b.Manifest.Requires = []module.Require{{Name: "a", Version: "v1.0.0"}}
	if _, err := module.SelectRoots(testCompiler(), []module.SelectionRoot{a, b}, nil); err == nil || !strings.Contains(err.Error(), "dependency cycle") {
		t.Fatalf("member cycle: %v", err)
	}
	putManifest(t, "external", "v1.0.0", "Require { name: \"a\", version: \"v1.0.0\" }\n")
	a.Manifest.Requires = []module.Require{{Name: "external", Version: "v1.0.0"}}
	b.Manifest.Requires = nil
	if _, err := module.SelectRoots(testCompiler(), []module.SelectionRoot{a, b}, nil); err == nil || !strings.Contains(err.Error(), "dependency cycle") {
		t.Fatalf("external cycle: %v", err)
	}
}

func TestSelectRootsRejectsConflictingClaims(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b module.Require
		want string
	}{
		{"alias", module.Require{Name: "x", Alias: "util", Version: "v1.0.0"}, module.Require{Name: "y", Alias: "util", Version: "v1.0.0"}, "aliases must be unique"},
		{"source", module.Require{Name: "github.com/org/x", Version: "v1.0.0", URL: "https://one.example/x"}, module.Require{Name: "github.com/org/x", Version: "v1.0.0", URL: "https://two.example/x"}, "cannot move"},
		{"member source", module.Require{Name: "github.com/org/b", Version: "v1.0.0", URL: "https://fork.example/b"}, module.Require{}, "conflicting source"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := module.SelectionRoot{Directory: "/workspace/a", Manifest: module.ModFile{Name: "github.com/org/a", Requires: []module.Require{tc.a}}}
			b := module.SelectionRoot{Directory: "/workspace/b", Manifest: module.ModFile{Name: "github.com/org/b"}}
			if tc.b.Name != "" {
				b.Manifest.Requires = []module.Require{tc.b}
			}
			_, err := module.SelectRoots(testCompiler(), []module.SelectionRoot{a, b}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%v", err)
			}
			if tc.name == "alias" && (!strings.Contains(err.Error(), "/workspace/a/mod.kg") || !strings.Contains(err.Error(), "/workspace/b/mod.kg")) {
				t.Fatalf("missing declaration sites: %v", err)
			}
		})
	}
}
