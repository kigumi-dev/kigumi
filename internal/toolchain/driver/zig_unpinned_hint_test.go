package driver_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/zig/store"
)

func TestNoCompilerErrorNamesTheUnpinnedStore(t *testing.T) {
	t.Parallel()
	o := testCompilerAt(t.TempDir())
	o.PathDirs = nil
	o.Home = t.TempDir()
	root, err := o.ZigStoreRoot("")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"0.9.0", "0.17.0"} {
		st, err := store.Stage(root, v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store.BinaryPath(st.Dir), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := st.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	m := cwdModule(t, o)
	_, err = driver.BuildWith(m, "prog", &bytes.Buffer{}, driver.BuildOptions{})
	if err == nil || !strings.Contains(err.Error(), "no C compiler found") || !strings.Contains(err.Error(), "0.9.0, 0.17.0") || !strings.Contains(err.Error(), `zig: Zig { version: "0.17.0" }`) {
		t.Fatalf("want the store's versions and the pin to add, got %v", err)
	}
}
