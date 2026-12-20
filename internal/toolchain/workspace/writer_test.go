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

func lockFixture(t *testing.T) (string, *workspace.ResolutionContext) {
	t.Helper()
	root := t.TempDir()
	member(t, root, "a", "example.com/a")
	write(t, root, "workspace.kg", "Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"a\" }\n")
	ctx, err := workspace.Read(filepath.Join(root, "workspace.kg"), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return root, ctx
}

func TestWorkspaceLockInputsAndWriter(t *testing.T) {
	root, ctx := lockFixture(t)
	state := module.EmptyLockState(module.LockKindWorkspace)
	state.Inputs = ctx.Inputs
	writer, err := ctx.BeginWrite(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := ctx.BeginWrite(context.Background()); err == nil || !strings.Contains(err.Error(), "already active") {
		t.Fatalf("concurrent writer: %v", err)
	}
	if err := writer.Save(state); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	before, err := os.ReadFile(ctx.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "a/lib.kg", "pub fn value() -> Int { 1 }\n")
	fresh, err := workspace.Read(ctx.File, workspace.Options{})
	if err != nil || fresh.Inputs != ctx.Inputs {
		t.Fatalf("source invalidates lock: %v", err)
	}
	if _, err := fresh.ReadLock(); err != nil {
		t.Fatal(err)
	}
	writer, err = ctx.BeginWrite(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	write(t, root, "a/mod.kg", "Module { name: \"example.com/a\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"example.com/x\", version: \"v1.0.0\" }\n")
	if err := writer.Save(state); err == nil || !strings.Contains(err.Error(), "inputs changed") {
		t.Fatalf("manifest mutation: %v", err)
	}
	after, _ := os.ReadFile(ctx.LockPath)
	if string(before) != string(after) {
		t.Fatal("failed write changed lock")
	}
	fresh, err = workspace.Read(ctx.File, workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.ReadLock(); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale lock: %v", err)
	}
}

func TestWorkspaceWriterPreservesLockOnCancellationAndExternalEdit(t *testing.T) {
	_, w := lockFixture(t)
	state := module.EmptyLockState(module.LockKindWorkspace)
	state.Inputs = w.Inputs
	if err := module.WriteLockStateFile(w.LockPath, state); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(w.LockPath)
	ctx, cancel := context.WithCancel(context.Background())
	writer, err := w.BeginWrite(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := writer.Save(state); err != context.Canceled {
		t.Fatalf("cancel: %v", err)
	}
	writer.Close()
	after, _ := os.ReadFile(w.LockPath)
	if string(before) != string(after) {
		t.Fatal("cancel changed lock")
	}
	writer, err = w.BeginWrite(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	edited := append([]byte("// external edit\n"), before...)
	if err := os.WriteFile(w.LockPath, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writer.Save(state); err == nil || !strings.Contains(err.Error(), "lock changed") {
		t.Fatalf("lock mutation: %v", err)
	}
	after, _ = os.ReadFile(w.LockPath)
	if string(edited) != string(after) {
		t.Fatal("external edit overwritten")
	}
}

func TestWorkspaceLockDigestPortable(t *testing.T) {
	_, first := lockFixture(t)
	_, second := lockFixture(t)
	if first.Inputs != second.Inputs {
		t.Fatal("absolute paths changed input digest")
	}
	if _, err := first.ReadLock(); err == nil || !strings.Contains(err.Error(), "workspace get") {
		t.Fatalf("missing lock: %v", err)
	}
}

func TestWorkspaceWriterPreservesLockOnSaveFailure(t *testing.T) {
	root, w := lockFixture(t)
	state := module.EmptyLockState(module.LockKindWorkspace)
	state.Inputs = w.Inputs
	if err := module.WriteLockStateFile(w.LockPath, state); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(w.LockPath)
	writer, err := w.BeginWrite(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(root, 0o700)
	err = writer.Save(state)
	if err == nil {
		t.Fatal("saving into an unwritable directory succeeded")
	}
	after, _ := os.ReadFile(w.LockPath)
	if string(before) != string(after) {
		t.Fatal("failed save changed lock")
	}
}
