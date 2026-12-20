package module_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
)

// Two aliases of the same real module and version must not share cached
// traversal/manifests when only one alias has a local Replace.
func TestSelectVersionsAliasesSeparateLocalOverrideManifests(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const dep = "github.com/acme/lib"
	putManifest(t, dep, "v1.0.0", "Require { name: \"example.com/fromcache\", version: \"v1.0.0\" }\n")
	putManifest(t, "example.com/fromcache", "v1.0.0", "")

	localDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(localDir, module.ManifestName), []byte(manifest(dep, "Require { name: \"example.com/fromlocal\", version: \"v1.0.0\" }\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	putManifest(t, "example.com/fromlocal", "v1.0.0", "")

	root := module.ModFile{Name: "example.com/app", Requires: []module.Require{
		{Name: dep, Version: "v1.0.0", Alias: "lib1"},
		{Name: dep, Version: "v1.0.0", Alias: "lib2"},
	}}
	local := module.Local{Replaces: map[string]string{"lib1": localDir}}
	sel, err := module.SelectVersions(testCompiler(), root, local)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"lib1", "lib2", "example.com/fromlocal", "example.com/fromcache"} {
		if _, ok := sel.Requires[key]; !ok {
			t.Fatalf("missing %s in selection: %+v", key, sel.Requires)
		}
	}
	if sel.Requires["lib1"].Version != "v1.0.0" || sel.Requires["lib2"].Version != "v1.0.0" {
		t.Fatalf("alias versions = %+v", sel.Requires)
	}
}

// A locally replaced range carries the synthetic "local" version and must
// merge with exact tags and commit hashes for the same key without semver or
// hash reconciliation errors.
func TestSelectVersionsLocalReplacementMergesRangeWithExact(t *testing.T) {
	const dep = "example.com/lib/v2"
	for _, other := range []string{"v2.0.0", lockCommit('a')} {
		t.Run(other, func(t *testing.T) {
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			putManifest(t, "example.com/mid", "v1.0.0", "Require { name: \""+dep+"\", version: \""+other+"\" }\n")
			localDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(localDir, module.ManifestName), []byte(manifest(dep, "")), 0o644); err != nil {
				t.Fatal(err)
			}
			rng, err := module.ParseVersionRange("^2.0.0")
			if err != nil {
				t.Fatal(err)
			}
			root := module.ModFile{Name: "example.com/app", Requires: []module.Require{
				{Name: "example.com/mid", Version: "v1.0.0"},
				{Name: dep, Version: "^2.0.0", Range: rng},
			}}
			local := module.Local{Replaces: map[string]string{dep: localDir}}
			sel, err := module.SelectVersions(testCompiler(), root, local)
			if err != nil {
				t.Fatalf("local replacement range + %s: %v", other, err)
			}
			if got := sel.Requires[dep].Version; got != "local" {
				t.Fatalf("selected version = %q, want local", got)
			}
		})
	}
}

// A `}` inside a string or comment must not end the parsed record span.
func TestRemoveRequiresRespectsBracesInStringsAndComments(t *testing.T) {
	root := t.TempDir()
	src := "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n" +
		"Require {\n" +
		"    name: \"example.com/dep\"\n" +
		"    version: \"v1.0.0\"\n" +
		"    url: \"https://example.com/a}b\"\n" +
		"    // a comment with } before the real close\n" +
		"}\n" +
		"Require { name: \"example.com/keep\", version: \"v1.0.0\" }\n"
	if err := os.WriteFile(filepath.Join(root, module.ManifestName), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := module.RemoveRequires(root, map[string]bool{"example.com/dep": true}); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(root, module.ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "a}b") || strings.Contains(string(out), "example.com/dep") {
		t.Fatalf("matched record survived:\n%s", out)
	}
	if !strings.Contains(string(out), `name: "example.com/keep"`) {
		t.Fatalf("unrelated record was removed:\n%s", out)
	}
	if _, ds := module.ParseModFile(token.NewFile(module.ManifestName, out)); len(ds) > 0 {
		t.Fatalf("removal output is invalid: %+v\n%s", ds, out)
	}
}

// Removing one record from a line with `;`-separated records must leave the
// other record intact and valid.
func TestRemoveRequiresSameLineSeparatedRecords(t *testing.T) {
	for _, remove := range []string{"example.com/a", "example.com/b"} {
		t.Run(remove, func(t *testing.T) {
			root := t.TempDir()
			src := "Module { name: \"app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n" +
				`Require { name: "example.com/a", version: "v1.0.0" }; Require { name: "example.com/b", version: "v1.0.0" }` + "\n"
			if err := os.WriteFile(filepath.Join(root, module.ManifestName), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := module.RemoveRequires(root, map[string]bool{remove: true}); err != nil {
				t.Fatal(err)
			}
			out, err := os.ReadFile(filepath.Join(root, module.ManifestName))
			if err != nil {
				t.Fatal(err)
			}
			keep := "example.com/a"
			if remove == "example.com/a" {
				keep = "example.com/b"
			}
			if !strings.Contains(string(out), `name: "`+keep+`"`) || strings.Contains(string(out), `name: "`+remove+`"`) {
				t.Fatalf("wrong record removed (remove %s):\n%s", remove, out)
			}
			if _, ds := module.ParseModFile(token.NewFile(module.ManifestName, out)); len(ds) > 0 {
				t.Fatalf("removal output is invalid: %+v\n%s", ds, out)
			}
		})
	}
}

func TestLockSourceEmptyURLRoundTrips(t *testing.T) {
	identity, err := module.NewSourceIdentity("example.com/local", "", "")
	if err != nil {
		t.Fatal(err)
	}
	state := module.EmptyLockState(module.LockKindModule)
	state.Inputs = lockDigest('1')
	state.Sources = []module.LockSource{{ID: module.LockSourceID(identity), Identity: identity}}
	data, err := module.EncodeLock(state)
	if err != nil {
		t.Fatalf("EncodeLock: %v", err)
	}
	decoded, err := module.DecodeLock(module.LockName, module.LockKindModule, data)
	if err != nil {
		t.Fatalf("DecodeLock: %v", err)
	}
	if len(decoded.Sources) != 1 || decoded.Sources[0].Identity.URL != "" || decoded.Sources[0].Identity != identity {
		t.Fatalf("source round trip = %+v", decoded.Sources)
	}
	if _, err := module.NewSourceIdentity("example.com/x", "https://example.com/a b", ""); err == nil {
		t.Fatal("invalid non-empty source URL was accepted")
	}
}

func TestPruneLockDropsStaleLocalReplacement(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	localDir := t.TempDir()
	local := module.Local{Replaces: map[string]string{"example.com/gone": localDir}}

	stale := module.Lock{Entries: map[string]module.LockEntry{
		"example.com/gone": {Name: "example.com/gone", Version: "v1.0.0"},
	}}
	next, changes, err := module.PruneLock(testCompiler(), module.ModFile{Name: "example.com/app"}, local, stale)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Entries) != 0 || len(changes) != 0 {
		t.Fatalf("stale replaced entry survived: %+v %+v", next.Entries, changes)
	}

	selected := module.ModFile{Name: "example.com/app", Requires: []module.Require{
		{Name: "example.com/gone", Version: "v1.0.0"},
	}}
	next, _, err = module.PruneLock(testCompiler(), selected, local, stale)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := next.Entries["example.com/gone"]; !ok {
		t.Fatalf("selected replaced entry was dropped: %+v", next.Entries)
	}
}

func TestRetainLockStateKeepsRootOriginEdges(t *testing.T) {
	state := sampleLockState(t, module.LockKindModule)
	state.Edges = []module.LockEdge{
		{From: "example.com/app", To: "example.com/lib/a"},
		{From: "example.com/lib/a", To: "libalias"},
		{From: "libalias", To: "example.com/lib/a"},
	}
	kept := module.Lock{Entries: map[string]module.LockEntry{
		"example.com/lib/a": {Name: "example.com/lib/a", Version: "v1.2.3"},
	}}
	out := module.RetainLockState(state, kept, lockDigest('1'))
	if len(out.Edges) != 1 || out.Edges[0] != (module.LockEdge{From: "example.com/app", To: "example.com/lib/a"}) {
		t.Fatalf("edges = %+v, want root-origin edge retained", out.Edges)
	}
}

func TestLockTagMatchesRequestedVersion(t *testing.T) {
	state := sampleLockState(t, module.LockKindModule)
	state.Resolutions[0].Tag = "v9.9.9"
	if _, err := module.EncodeLock(state); err == nil || !strings.Contains(err.Error(), "tag") {
		t.Fatalf("mismatched recorded tag error = %v", err)
	}

	withBuild := sampleLockState(t, module.LockKindModule)
	oldID := withBuild.Resolutions[0].ID
	newID := module.LockResolutionID(withBuild.Sources[0].ID, "v1.2.3+meta")
	withBuild.Resolutions[0].ID = newID
	withBuild.Resolutions[0].Requested = "v1.2.3+meta"
	withBuild.Resolutions[0].Tag = "v1.2.3+meta"
	for i := range withBuild.Locks {
		if withBuild.Locks[i].ResolutionID == oldID {
			withBuild.Locks[i].ResolutionID = newID
		}
	}
	data, err := module.EncodeLock(withBuild)
	if err != nil {
		t.Fatalf("build metadata tag request rejected: %v", err)
	}
	if _, err := module.DecodeLock(module.LockName, module.LockKindModule, data); err != nil {
		t.Fatalf("round trip with build metadata tag: %v", err)
	}
}

func TestResolvedRevisionPseudoTimeMatches(t *testing.T) {
	src := module.SourceIdentity{Name: "github.com/acme/lib"}
	commit := commitWithSuffix(t, "123456789abc", "1")
	baseCommit := commitWithSuffix(t, "abcdef123456", "2")
	baseVersion := mustCanonical(t, "v1.2.3")
	r := module.ResolvedRevision{
		Request: module.RevisionRequest{Version: pseudoB, Source: src},
		Version: mustCanonical(t, pseudoB),
		Commit:  commit,
		Time:    pseudoTime,
		Origin:  module.RevisionPseudo,
		Base:    &module.RevisionBase{Version: baseVersion, Tag: "v1.2.3", Commit: baseCommit},
	}
	if err := r.Validate(); err != nil {
		t.Fatalf("valid pseudo revision rejected: %v", err)
	}
	r.Time = pseudoTime.Add(time.Second)
	if err := r.Validate(); err == nil {
		t.Fatal("pseudo-version with mismatched committer time accepted")
	} else if got := revisionCode(t, err); got != module.ErrRevisionPseudoTime {
		t.Fatalf("code = %s, want %s", got, module.ErrRevisionPseudoTime)
	}
}

func TestVersionRangeRejectsLeadingZeroAndOverflow(t *testing.T) {
	for _, r := range []string{
		"^01.2.3",
		"1.02",
		"01",
		"v01.2.3",
		"^9223372036854775807",
		"~9223372036854775807",
		"<=9223372036854775807",
		">9223372036854775807",
		"9223372036854775808",
	} {
		if _, err := module.ParseVersionRange(r); err == nil {
			t.Errorf("ParseVersionRange(%q) accepted invalid range", r)
		}
	}
}

func TestRepoOfGitSuffixIsIdempotent(t *testing.T) {
	url, sub, ok := module.RepoOf(module.Require{Name: "github.com/acme/repo.git/sub"})
	if !ok || url != "https://github.com/acme/repo.git" || sub != "sub" {
		t.Fatalf("RepoOf = %q, %q, %v", url, sub, ok)
	}
	url, sub, ok = module.RepoOf(module.Require{Name: "github.com/acme/mono.git/tool/v2"})
	if !ok || url != "https://github.com/acme/mono.git" || sub != "tool/v2" {
		t.Fatalf("RepoOf nested = %q, %q, %v", url, sub, ok)
	}
}

func TestScriptManifestLeavesParserDiagnosticsOnTree(t *testing.T) {
	src := "Toolchain { kigumi: Kigumi { version: \">=0.1\" } }\nlet x =\n"
	tree := syntax.Parse(token.NewFile("tool.kg", []byte(src)))
	mf, n, ds := module.ScriptManifest(tree)
	if n != 1 || len(ds) != 0 || mf.Toolchain.Kigumi.Version != ">=0.1" {
		t.Fatalf("ScriptManifest = %+v n %d ds %+v, want decoded manifest without parser diagnostics", mf, n, ds)
	}
	if len(tree.Diags) == 0 {
		t.Fatal("parser diagnostic was removed from the tree")
	}
	path := filepath.Join(t.TempDir(), "tool.kg")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := module.ReadScriptManifest(path); err == nil {
		t.Fatal("malformed script manifest was accepted")
	}
	plain := syntax.Parse(token.NewFile("plain.kg", []byte("let x =\n")))
	_, n, ds = module.ScriptManifest(plain)
	if n != 0 || len(ds) != 0 || len(plain.Diags) == 0 {
		t.Fatalf("plain malformed script = n %d ds %+v tree %+v, want tree-owned parse diagnostic", n, ds, plain.Diags)
	}
	warn := "Toolchain { kigumi: Kigumi { version: \">=0.1\" } }\npub pub fn helper() -> Void {}\n"
	warnTree := syntax.Parse(token.NewFile("warn.kg", []byte(warn)))
	if _, n, ds = module.ScriptManifest(warnTree); n != 1 || len(ds) != 0 || len(warnTree.Diags) == 0 {
		t.Fatalf("warning script = n %d ds %+v tree %+v", n, ds, warnTree.Diags)
	}
	if err := os.WriteFile(path, []byte(warn), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, has, err := module.ReadScriptManifest(path); err != nil || !has {
		t.Fatalf("warning-only script manifest = has %v err %v, want accepted", has, err)
	}
}

func TestVendorTreeEscapesModulePaths(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const name = "example.com/Acme/Lib"
	putManifest(t, name, "v1.0.0", "")
	cacheDir, err := module.CacheDir(testCompiler(), module.Require{Name: name, Version: "v1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	hash, err := module.TreeHash(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	rootManifest := "Module { name: \"example.com/app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"" + name + "\", version: \"v1.0.0\" }\n"
	if err := os.WriteFile(filepath.Join(root, module.ManifestName), []byte(rootManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	state, err := module.SelectedLockState(lockDigest('1'), map[string]module.LockEntry{
		name: {Name: name, Version: "v1.0.0", Commit: lockCommit('a'), Hash: hash},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := module.WriteLockState(root, state); err != nil {
		t.Fatal(err)
	}
	mods, err := module.VendorTree(testCompiler(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 1 || mods[0].Name != name {
		t.Fatalf("vendored modules = %+v", mods)
	}
	wantDir := filepath.Join(module.VendorDir(root), "example.com", "!acme", "!lib")
	if _, err := os.Stat(filepath.Join(wantDir, module.ManifestName)); err != nil {
		t.Fatalf("escaped vendor path missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(module.VendorDir(root), "example.com", "Acme")); !os.IsNotExist(err) {
		t.Fatalf("raw module path was used in vendor: %v", err)
	}
	local, err := module.ReadLocal(testCompiler(), root)
	if err != nil {
		t.Fatal(err)
	}
	if local, err = local.WithVendor(root); err != nil {
		t.Fatal(err)
	}
	dir, missing, err := module.DepDir(testCompiler(), local, module.Require{Name: name, Version: "v1.0.0"}, true)
	if err != nil || missing {
		t.Fatalf("DepDir = %q missing %v err %v", dir, missing, err)
	}
	if dir != module.VendorModuleDir(module.VendorDir(root), name) {
		t.Fatalf("DepDir = %q, want escaped vendor module dir", dir)
	}
}
