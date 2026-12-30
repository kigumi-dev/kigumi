package driver_test

import (
	"bytes"
	"kigumi/internal/devkit/hosttool"
	"os/exec"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/driver"
)

// C `bool` imports as Bool, as a parameter, a result and a record field.
func TestAotHeaderImportBool(t *testing.T) {
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	if _, ok := hosttool.ManagedZig(testCompiler().Home); !ok {
		t.Skip("no zig")
	}
	root, err := filepath.Abs("../../../testdata/native/header_import/bool")
	if err != nil {
		t.Fatal(err)
	}
	std, err := filepath.Abs("../../../std")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KIGUMI_CFLAGS", filepath.Join(root, "helper.c"))
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	if d := m.Diagnostics(); d != "" {
		t.Fatalf("unexpected diagnostics:\n%s", d)
	}
	exe := filepath.Join(t.TempDir(), "prog")
	var buildErr bytes.Buffer
	ok, err := testBuild(m, exe, &buildErr)
	if err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	out, err := exec.Command(exe).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	want := "made true 3 false\n" +
		"not false true\n" +
		"sum 15\n"
	if string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
}
