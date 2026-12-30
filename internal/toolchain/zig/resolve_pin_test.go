package zig_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"kigumi/internal/toolchain/version"
	"kigumi/internal/toolchain/zig"
	"kigumi/internal/toolchain/zig/store"
)

func writeExecutable(path, version string) error {
	return os.WriteFile(path, []byte("#!/bin/sh\nif [ \"$1\" = version ]; then echo '"+version+"'; exit 0; fi\nexit 1\n"), 0o755)
}

func installFake(t *testing.T, root, version string) {
	t.Helper()
	st, err := store.Stage(root, version)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeExecutable(store.BinaryPath(st.Dir), version); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteManifest(st.Dir, store.Manifest{Version: version, InstalledAt: time.Now(), Obtained: "release"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestForModuleExplicitBeatsStore(t *testing.T) {
	root := t.TempDir()
	installFake(t, root, "0.17.0")
	explicit := fakeZig(t, "0.17.0")

	r := zig.ForModule(root, explicit, "0.17.0")
	if r.Source != "$KIGUMI_ZIG" || r.Path != explicit || r.Mismatch {
		t.Fatalf("%+v", r)
	}
}

func TestForModuleExplicitMismatchIsReported(t *testing.T) {
	r := zig.ForModule(t.TempDir(), fakeZig(t, "0.16.0-dev.2287+eb3f16db5"), "0.17.0")
	if !r.Mismatch || r.Version != "0.16.0-dev.2287+eb3f16db5" {
		t.Fatalf("%+v", r)
	}
}

func TestForModuleUsesStorePin(t *testing.T) {
	root := t.TempDir()
	installFake(t, root, "0.16.0")
	r := zig.ForModule(root, "", "0.16.0")
	if r.Source != "managed store" || r.Path != filepath.Join(root, "0.16.0", store.BinaryName()) {
		t.Fatalf("%+v", r)
	}
}

func TestForModuleUnpinnedUsesDefaultVersion(t *testing.T) {
	root := t.TempDir()
	installFake(t, root, version.Zig)
	installFake(t, root, "0.16.0")
	r := zig.ForModule(root, "", "")
	if r.Path != filepath.Join(root, version.Zig, store.BinaryName()) {
		t.Fatalf("%+v", r)
	}
}

func TestForModuleMissingFromStoreHasNoPath(t *testing.T) {
	r := zig.ForModule(t.TempDir(), "", "")
	if r.Path != "" || r.Err == nil || r.Want != version.Zig {
		t.Fatalf("%+v", r)
	}
}
