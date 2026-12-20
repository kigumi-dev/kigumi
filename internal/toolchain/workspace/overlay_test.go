package workspace_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/workspace"
)

func TestWorkspaceOverlayReadsWithoutWriting(t *testing.T) {
	root, saved := lockFixture(t)
	state := module.EmptyLockState(module.LockKindWorkspace)
	state.Inputs = saved.Inputs
	if err := module.WriteLockStateFile(saved.LockPath, state); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(saved.LockPath)
	file := filepath.Join(root, "a/mod.kg")
	overlay := map[string][]byte{file: []byte("Module { name: \"example.com/edited\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")}
	edited, err := workspace.ReadOverlay(saved.File, workspace.Options{}, overlay)
	if err != nil {
		t.Fatal(err)
	}
	if edited.Members[0].Name != "example.com/edited" || edited.Inputs == saved.Inputs {
		t.Fatal("overlay ignored")
	}
	if _, err := edited.ReadLock(); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale: %v", err)
	}
	if _, err := edited.BeginWrite(context.Background()); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("writer: %v", err)
	}
	state.Inputs = edited.Inputs
	data, err := module.EncodeLock(state)
	if err != nil {
		t.Fatal(err)
	}
	overlay[saved.LockPath] = data
	repaired, err := workspace.ReadOverlay(saved.File, workspace.Options{}, overlay)
	if err != nil {
		t.Fatal(err)
	}
	data[0] = '!'
	overlay[file][0] = '!'
	if _, err := repaired.ReadLock(); err != nil {
		t.Fatalf("overlay not captured immutably: %v", err)
	}
	after, _ := os.ReadFile(saved.LockPath)
	if string(after) != string(before) {
		t.Fatal("overlay wrote shared lock")
	}
	fresh, err := workspace.Read(saved.File, workspace.Options{})
	if err != nil || fresh.Inputs != saved.Inputs {
		t.Fatalf("overlay wrote manifest: %v", err)
	}
}

func TestWorkspaceOverlayChecksLocalSettings(t *testing.T) {
	root, saved := lockFixture(t)
	overlay := map[string][]byte{filepath.Join(root, "mod.local.kg"): []byte("Replace { name: \"example.com/a\", path: \"a\" }\n")}
	if _, err := workspace.ReadOverlay(saved.File, workspace.Options{}, overlay); err == nil || !strings.Contains(err.Error(), "Replace") {
		t.Fatalf("local: %v", err)
	}
	if _, err := workspace.ReadOverlay(saved.File, workspace.Options{NoLocal: true}, overlay); err != nil {
		t.Fatal(err)
	}
}
