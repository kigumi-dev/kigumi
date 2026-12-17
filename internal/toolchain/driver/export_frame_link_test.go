package driver_test

import (
	"bytes"
	"debug/elf"
	"path/filepath"
	"slices"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

var foreignSymbols = []string{"rt_foreign", "foreign_abort", "rt_sys_abort", "abort"}

func linkedSymbols(t *testing.T, fixture string) []string {
	t.Helper()
	requireZig(t)
	target, err := buildconfig.ParseTarget(testCompiler(), "x86_64-linux-musl", "")
	if err != nil {
		t.Fatal(err)
	}
	root, _, _, _ := loadRunFixture(t, fixturePath(t, fixture))
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std", Entry: "main/main.kg"})
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "prog")
	var buildErr bytes.Buffer
	if ok, err := driver.BuildWith(m, exe, &buildErr, driver.BuildOptions{Target: target}); err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	f, err := elf.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	syms, err := f.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range syms {
		names = append(names, s.Name)
	}
	return names
}

func TestExportFrameLinkedOnlyWithExports(t *testing.T) {
	t.Parallel()
	plain := linkedSymbols(t, "run/hello")
	for _, name := range foreignSymbols {
		if slices.Contains(plain, name) {
			t.Errorf("a program without export(C) links %s", name)
		}
	}
	exported := linkedSymbols(t, "run/export_register_abi")
	for _, name := range []string{"rt_foreign", "foreign_abort"} {
		if !slices.Contains(exported, name) {
			t.Errorf("a program with export(C) does not link %s", name)
		}
	}
}
