package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

func TestEditorWorkspaceDefinitionAndSourceEdit(t *testing.T) {
	root, s, ctx, _ := editorWorkspaceFixture(t)
	if err := s.Initialized(ctx, &protocol.InitializedParams{}); err != nil {
		t.Fatal(err)
	}
	snap := workspaceSnapshot(t, s, ctx, root)
	if snap.res.HasErrors() {
		t.Fatal(snap.res.Render())
	}
	at := protocol.TextDocumentPositionParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(filepath.Join(root, "app/main.kg"))}, Position: protocol.Position{Line: 1, Character: 14}}
	def, err := s.Definition(ctx, &protocol.DefinitionParams{TextDocumentPositionParams: at})
	loc, ok := def.(*protocol.Location)
	if err != nil || !ok || loc.URI != uri.File(filepath.Join(root, "lib/lib.kg")) {
		t.Fatalf("definition: %v %+v", err, def)
	}
	renamed := at
	renamed.Position = protocol.Position{Line: 1, Character: 4}
	edit, err := s.Rename(ctx, &protocol.RenameParams{TextDocumentPositionParams: renamed, NewName: "answer"})
	if err != nil || edit == nil || len(edit.Changes[at.TextDocument.URI]) != 2 {
		t.Fatalf("rename reload: %v %+v", err, edit)
	}
	found := false
	for _, origin := range snap.origins {
		if origin.path == filepath.Join(root, "lib/lib.kg") {
			found = origin.kind == originMember && !origin.editable
		}
	}
	if !found {
		t.Fatal("member classified as fetched cache")
	}
	other := t.TempDir()
	otherFile := workspaceFile(t, other, "main.kg", "fn own() -> Int { 1 }\n")
	s.roots = append(s.roots, other)
	s.load(ctx, other, uri.File(otherFile))
	generation := s.state(other).gen
	openWorkspaceDocument(t, s, ctx, filepath.Join(root, "lib/lib.kg"), "pub fn value() -> String { \"edited\" }\n")
	if !workspaceSnapshot(t, s, ctx, root).res.HasErrors() {
		t.Fatal("member source overlay was ignored")
	}
	if s.state(other).gen != generation {
		t.Fatal("unrelated editor root invalidated")
	}
	if err := s.DidClose(ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(filepath.Join(root, "lib/lib.kg"))}}); err != nil {
		t.Fatal(err)
	}
	if workspaceSnapshot(t, s, ctx, root).res.HasErrors() {
		t.Fatal("closed source overlay retained")
	}
}

func TestEditorWorkspaceUnsavedManifestAndLockRepair(t *testing.T) {
	root, s, ctx, rec := editorWorkspaceFixture(t)
	app := filepath.Join(root, "app/main.kg")
	text, _ := os.ReadFile(app)
	openWorkspaceDocument(t, s, ctx, app, string(text))
	workspaceSnapshot(t, s, ctx, root)
	manifest := filepath.Join(root, "lib/mod.kg")
	saved, _ := os.ReadFile(manifest)
	openWorkspaceDocument(t, s, ctx, manifest, string(saved))
	s.WithDebounce(time.Hour)
	defer s.Shutdown(ctx)
	edited := string(saved) + "// changed in editor\n"
	if err := s.DidChange(ctx, &protocol.DidChangeTextDocumentParams{TextDocument: protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.File(manifest)}, Version: 2}, ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: edited}}}); err != nil {
		t.Fatal(err)
	}
	snap := s.loadDoc(ctx, uri.File(app))
	if snap.mod != nil || snap.err == nil || !strings.Contains(snap.err.Error(), "stale") {
		t.Fatalf("stale snapshot reused: %v", snap.err)
	}
	if len(rec.diagnostics[uri.File(filepath.Join(root, "workspace.kg"))]) == 0 {
		t.Fatal("stale overlay not diagnosed")
	}
	repaired := workspaceLock(t, root, s.openOverlay(), false)
	s.WithDebounce(0)
	openWorkspaceDocument(t, s, ctx, filepath.Join(root, "workspace.lock.kg"), string(repaired))
	if workspaceSnapshot(t, s, ctx, root).res.HasErrors() {
		t.Fatal("repaired overlay still invalid")
	}
	if len(rec.diagnostics[uri.File(filepath.Join(root, "workspace.kg"))]) != 0 || len(rec.diagnostics[uri.File(app)]) != 0 {
		t.Fatal("stale diagnostics not cleared")
	}
	openWorkspaceDocument(t, s, ctx, filepath.Join(root, "workspace.lock.kg"), "broken lock\n")
	if snap := s.loadDoc(ctx, uri.File(app)); snap.mod != nil || snap.err == nil {
		t.Fatal("invalid unsaved lock fell back to disk")
	}
	openWorkspaceDocument(t, s, ctx, filepath.Join(root, "workspace.lock.kg"), string(repaired))
	workspaceSnapshot(t, s, ctx, root)
	after, _ := os.ReadFile(manifest)
	if string(after) != string(saved) {
		t.Fatal("LSP wrote unsaved manifest")
	}
	disk, _ := os.ReadFile(filepath.Join(root, "workspace.lock.kg"))
	if string(disk) == string(repaired) {
		t.Fatal("LSP wrote unsaved lock")
	}
}

func TestEditorWorkspaceMemberChangesAndWatchedLock(t *testing.T) {
	root, s, ctx, rec := editorWorkspaceFixture(t)
	workspaceSnapshot(t, s, ctx, root)
	workspaceFile(t, root, "extra/mod.kg", "Module { name: \"example.com/extra\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	workspaceFile(t, root, "extra/extra.kg", "pub fn extra() -> Int { 0 }\n")
	file := filepath.Join(root, "workspace.kg")
	saved, _ := os.ReadFile(file)
	openWorkspaceDocument(t, s, ctx, file, string(saved)+"Member { path: \"extra\" }\n")
	if len(s.dependencyWorkspace.context.Members) != 3 || s.dependencyWorkspace.err == nil {
		t.Fatal("added member not captured/stale")
	}
	lock := workspaceLock(t, root, s.openOverlay(), false)
	openWorkspaceDocument(t, s, ctx, filepath.Join(root, "workspace.lock.kg"), string(lock))
	workspaceSnapshot(t, s, ctx, root)
	openWorkspaceDocument(t, s, ctx, file, string(saved))
	lock = workspaceLock(t, root, s.openOverlay(), false)
	openWorkspaceDocument(t, s, ctx, filepath.Join(root, "workspace.lock.kg"), string(lock))
	if len(s.dependencyWorkspace.context.Members) != 2 {
		t.Fatal("removed member retained")
	}
	for _, path := range []string{file, filepath.Join(root, "workspace.lock.kg")} {
		if err := s.DidClose(ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(path)}}); err != nil {
			t.Fatal(err)
		}
	}
	lockFile := filepath.Join(root, "workspace.lock.kg")
	savedLock, _ := os.ReadFile(lockFile)
	notify := func() {
		t.Helper()
		if err := s.DidChangeWatchedFiles(ctx, &protocol.DidChangeWatchedFilesParams{Changes: []protocol.FileEvent{{URI: uri.File(lockFile), Type: protocol.FileChangeTypeChanged}}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(lockFile, []byte("invalid replacement\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	notify()
	if snap := s.loadDoc(ctx, uri.File(filepath.Join(root, "app/main.kg"))); snap.mod != nil {
		t.Fatal("watched lock kept old snapshot")
	}
	tmp := workspaceFile(t, root, "next.lock", string(savedLock))
	if err := os.Rename(tmp, lockFile); err != nil {
		t.Fatal(err)
	}
	notify()
	workspaceSnapshot(t, s, ctx, root)
	if len(rec.diagnostics[uri.File(file)]) != 0 {
		t.Fatal("lock repair did not clear error")
	}
}

func TestEditorWorkspaceRequiresExplicitSetting(t *testing.T) {
	root, explicit, ctx, _ := editorWorkspaceFixture(t)
	s := newServer(explicit.stdRoot)
	s.roots = []string{root}
	snap := s.loadDoc(ctx, uri.File(filepath.Join(root, "app/main.kg")))
	if snap.err == nil || !strings.Contains(snap.err.Error(), "mod.lock.kg") {
		t.Fatalf("workspace auto-discovered: %v", snap.err)
	}
	if s.workspaceMode() != "module" {
		t.Fatal(s.workspaceMode())
	}
	if ds := explicit.manifestDiagnostics(uri.File(filepath.Join(root, "workspace.lock.kg"))); len(ds) != 0 {
		t.Fatalf("workspace lock decoded as module lock: %v", ds)
	}
}

func TestEditorWorkspaceBuildFile(t *testing.T) {
	root, s, ctx, _ := editorWorkspaceFixture(t)
	source := "import build from std/build\nimport {value} from example.com/lib\nfn configure(b: build.Builder) -> Void! {\n    if value() == 42 { let app = b.executable(\"app\", \".\", b.request().target())? }\n}\n"
	path := workspaceFile(t, root, "app/build.kg", source)
	openWorkspaceDocument(t, s, ctx, path, source)
	snap := workspaceSnapshot(t, s, ctx, root)
	if snap.build == nil || snap.build.HasErrors() {
		t.Fatalf("build.kg reload: %+v", snap.build)
	}
}

func TestEditorWorkspaceInvalidAddedMemberDoesNotFallBack(t *testing.T) {
	root, s, ctx, _ := editorWorkspaceFixture(t)
	workspaceSnapshot(t, s, ctx, root)
	extra := filepath.Join(root, "extra")
	manifest := workspaceFile(t, root, "extra/mod.kg", "invalid manifest\n")
	source := workspaceFile(t, root, "extra/extra.kg", "pub fn extra() -> Int { 0 }\n")
	file := filepath.Join(root, "workspace.kg")
	data, _ := os.ReadFile(file)
	openWorkspaceDocument(t, s, ctx, file, string(data)+"Member { path: \"extra\" }\n")
	resolved, err := s.workspaceFor(extra, s.openOverlay())
	if resolved != nil || err == nil {
		t.Fatalf("added invalid member fell back to module mode: %v %+v", err, resolved)
	}
	snap := s.loadDoc(ctx, uri.File(source))
	if snap.mod != nil || snap.err == nil {
		t.Fatal("invalid added member got a module snapshot")
	}
	openWorkspaceDocument(t, s, ctx, manifest, "Module { name: \"example.com/extra\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	lock := workspaceLock(t, root, s.openOverlay(), false)
	openWorkspaceDocument(t, s, ctx, filepath.Join(root, "workspace.lock.kg"), string(lock))
	snap = s.loadDocFresh(ctx, uri.File(source))
	if snap.mod == nil || snap.res == nil || snap.res.HasErrors() {
		t.Fatalf("added member repair failed: %v", snap.err)
	}
}

func TestEditorWorkspaceMissingMemberManifestDoesNotFallBack(t *testing.T) {
	root, s, ctx, _ := editorWorkspaceFixture(t)
	workspaceSnapshot(t, s, ctx, root)
	source := workspaceFile(t, root, "extra/extra.kg", "pub fn extra() -> Int { 0 }\n")
	file := filepath.Join(root, "workspace.kg")
	data, _ := os.ReadFile(file)
	openWorkspaceDocument(t, s, ctx, file, string(data)+"Member { path: \"extra\" }\n")
	if got := s.moduleRoot(source); got != filepath.Dir(source) {
		t.Fatalf("missing manifest changed member root to %s", got)
	}
	snap := s.loadDoc(ctx, uri.File(source))
	if snap.mod != nil || snap.err == nil || !strings.Contains(snap.err.Error(), "needs mod.kg") {
		t.Fatalf("missing manifest fell back to module mode: %v", snap.err)
	}
}
