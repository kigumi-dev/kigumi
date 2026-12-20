package release

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/acquire"
)

func TestReleasePlanReadsOldTransitiveManifest(t *testing.T) {
	o := fixture(t)
	fixtureWrite(t, o.Repository, "lib/mod.kg", "Module { name: \"github.com/example/release/lib\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"missing\", version: \"v0.1.0\", url: \"file:///nonexistent/release-old-transitive\" }\n")
	fixtureGit(t, o.Repository, "add", ".")
	fixtureGit(t, o.Repository, "commit", "-qm", "old dependency")
	old := fixtureGit(t, o.Repository, "rev-parse", "HEAD")
	remote := strings.TrimPrefix(o.Git.Transport[fixtureURL], "file://")
	fixtureGit(t, remote, "fetch", "-q", o.Repository, old+":refs/tags/lib/v0.0.1")
	fixtureWrite(t, o.Repository, "lib/mod.kg", "Module { name: \"github.com/example/release/lib\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	fixtureWrite(t, o.Repository, "app/mod.kg", "Module { name: \"github.com/example/release/app\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"github.com/example/release/lib\", version: \"v0.0.1\" }\n")
	fixtureGit(t, o.Repository, "add", ".")
	fixtureGit(t, o.Repository, "commit", "-qm", "new candidate")
	o.Candidate = fixtureGit(t, o.Repository, "rev-parse", "HEAD")
	p, err := Run(o)
	if err == nil || !strings.Contains(err.Error(), "missing") || p.Status == "complete" {
		t.Fatalf("old manifest was bypassed: %v %+v", err, p)
	}
}

func TestReleasePlanIndependentVersionsDoNotInheritHigherPin(t *testing.T) {
	o := fixture(t)
	external := t.TempDir()
	fixtureGit(t, external, "init", "-q")
	fixtureWrite(t, external, "mod.kg", "Module { name: \"github.com/example/external\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	fixtureWrite(t, external, "lib.kg", "pub fn value() -> Int { 1 }\n")
	fixtureGit(t, external, "add", ".")
	fixtureGit(t, external, "commit", "-qm", "first")
	fixtureGit(t, external, "tag", "v0.1.0")
	fixtureWrite(t, external, "lib.kg", "pub fn value() -> Int { 2 }\n")
	fixtureGit(t, external, "add", ".")
	fixtureGit(t, external, "commit", "-qm", "second")
	fixtureGit(t, external, "tag", "v0.2.0")
	for member, version := range map[string]string{"app": "v0.1.0", "lib": "v0.2.0"} {
		text := fmt.Sprintf("Module { name: %q }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"github.com/example/external\", version: %q, url: %q }\n", "github.com/example/release/"+member, version, "file://"+external)
		fixtureWrite(t, o.Repository, member+"/mod.kg", text)
	}
	fixtureWrite(t, o.Repository, "app/app.kg", "pub fn result() -> Int { 1 }\n")
	lib := filepath.Join(o.Repository, "lib")
	mf, _, err := module.ReadModFile(lib)
	if err != nil {
		t.Fatal(err)
	}
	compiler := o.Compiler
	compiler.CacheDir = t.TempDir()
	manifest, err := os.ReadFile(filepath.Join(lib, module.ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	result, err := acquire.Run(acquire.Options{Compiler: compiler, Git: o.Git, Kind: module.LockKindModule, Inputs: module.LockInputsDigest(module.LockResolverOrderedV1, [][]byte{manifest}, nil), Select: func(resolve module.VersionResolver) (*module.Selection, error) {
		return module.SelectVersionsResolved(compiler, mf, module.Local{}, resolve)
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err = module.WriteLockState(lib, result.State); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, o.Repository, "add", ".")
	fixtureGit(t, o.Repository, "commit", "-qm", "external requests")
	o.Candidate = fixtureGit(t, o.Repository, "rev-parse", "HEAD")
	p, err := Run(o)
	if err == nil || len(p.Graphs) != 5 {
		t.Fatalf("graphs: %v %+v", err, p)
	}
	for _, g := range p.Graphs {
		want := "v0.2.0"
		if len(g.Members) == 1 && g.Members[0] == "app" {
			want = "v0.1.0"
		}
		found := false
		for _, b := range g.Bindings {
			if b.Name == "github.com/example/external" {
				found = true
				if b.SelectedVersion() != want {
					t.Fatalf("%s selected %s, want %s", g.ID, b.SelectedVersion(), want)
				}
			}
		}
		if !found {
			t.Fatalf("%s has no external dependency", g.ID)
		}
	}
}

func TestReleaseExternalPinRequiresTheSameKeyAndRequest(t *testing.T) {
	request := module.Require{Name: "github.com/example/external", Version: "v0.1.0", Alias: "left"}
	identity, err := module.NewRevisionRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	pins := externalPins{bindings: map[string][]module.LockEntry{"left": {{Revision: &module.ResolvedRevision{Request: identity}}}}}
	if !pins.matches(request) {
		t.Fatal("matching external pin not reused")
	}
	request.Alias = "right"
	if pins.matches(request) {
		t.Fatal("different alias reused the old pin")
	}
	request.Alias = "left"
	request.Version = "v0.2.0"
	if pins.matches(request) {
		t.Fatal("different version reused the old pin")
	}
	request.Version = "v0.1.0"
	request.URL = "https://github.com/example/other"
	if pins.matches(request) {
		t.Fatal("different source reused the old pin")
	}
}

func TestReleasePublicSnapshotRejectsAddedRef(t *testing.T) {
	o := fixture(t)
	c := candidate{opts: o, repo: strings.TrimPrefix(o.Git.Transport[fixtureURL], "file://")}
	refs, err := c.publicRefs(fixtureURL)
	if err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, c.repo, "fetch", "-q", o.Repository, o.Candidate+":refs/tags/lib/v0.1.0")
	if err = c.checkPublicSnapshot(refs); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("concurrent new ref accepted: %v", err)
	}
}
