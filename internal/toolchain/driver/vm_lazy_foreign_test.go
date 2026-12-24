package driver_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func lazyForeignModule(t *testing.T, run string) *driver.Module {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"lazyforeign\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	src := "extern(C) {\n    fn abs(x: i32) -> i32\n}\n\nfn main() -> Void! {\n    if " + run + " { unsafe { _ = abs(-1) } }\n    print(\"done\")\n    Ok(())\n}\n"
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRunForeignCallInDeadBranch(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code, err := driver.RunWith(lazyForeignModule(t, "false"), driver.RunOptions{}, &out, &errOut, nil)
	if err != nil || code != 0 || out.String() != "done\n" {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}

func TestRunForeignCallFailsWhenExecuted(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code, err := driver.RunWith(lazyForeignModule(t, "true"), driver.RunOptions{}, &out, &errOut, nil)
	if err == nil || code != 1 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	for _, want := range []string{"foreign function abs is not supported by the VM (called from ", "main.kg:6", "kigumi build"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err.Error(), want)
		}
	}
}

func TestSecretSanKeepsLoadTimeRefusalForForeignCalls(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	_, err := driver.RunWith(lazyForeignModule(t, "false"), driver.RunOptions{SecretSan: true}, &out, &errOut, nil)
	if err == nil || !strings.Contains(err.Error(), "--secret-san cannot check this program") {
		t.Fatalf("want the --secret-san refusal, got %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("a refused run wrote %q", out.String())
	}
}
