package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

const procPwdSrc = `import os from std/os
import shell from std/shell

let sh = host.shell()
let ps = host.processes()

fn shellPwd(sh: shell.Shell) -> String {
    match $"/usr/bin/printenv PWD" |> shell.captureAllowingFailure(sh) {
        Ok(c) -> "${String.fromBytes(c.stdout) || ""}|${c.statuses.get(0) || -1}"
        Err(e) -> "err:${e.message()}"
    }
}

host.chdir("sub")?
host.setEnv("PWD", "explicit-test-pwd")?
print "shell-set=${shellPwd(sh)}"
let mut setChild = ps.spawn("/usr/bin/printenv", Array.of("PWD"))?
print "spawn-set=${setChild.wait()?}"
host.unsetEnv("PWD")?
print "shell-unset=${shellPwd(sh)}"
let mut unsetChild = ps.spawn("/usr/bin/printenv", Array.of("PWD"))?
print "spawn-unset=${unsetChild.wait()?}"
`

func TestChildProcessPreservesExplicitPwd(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("POSIX PWD inheritance contract")
	}
	if _, err := os.Stat("/usr/bin/printenv"); err != nil {
		t.Skip("/usr/bin/printenv unavailable")
	}
	std, _ := filepath.Abs("../../../std")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte(procPwdSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"shell-set=explicit-test-pwd\n|0", "spawn-set=0", "shell-unset=|1", "spawn-unset=1"}
	check := func(label, out string) {
		t.Helper()
		for _, line := range want {
			if !strings.Contains(out, line) {
				t.Errorf("%s: output lacks %q:\n%s", label, line, out)
			}
		}
	}

	t.Run("vm", func(t *testing.T) {
		oldWD, _ := os.Getwd()
		oldPwd, hadPwd := os.LookupEnv("PWD")
		devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		oldStdout := os.Stdout
		os.Stdout = devNull
		t.Cleanup(func() {
			os.Stdout = oldStdout
			devNull.Close()
			_ = os.Chdir(oldWD)
			if hadPwd {
				_ = os.Setenv("PWD", oldPwd)
			} else {
				_ = os.Unsetenv("PWD")
			}
		})
		var out, errOut bytes.Buffer
		code, err := driver.RunWith(m, driver.RunOptions{Cwd: root}, &out, &errOut, []string{"main.kg"})
		if err != nil || code != 0 {
			t.Fatalf("vm: err %v exit %d\nstderr: %s", err, code, errOut.String())
		}
		check("vm", out.String())
	})

	t.Run("native", func(t *testing.T) {
		if testCompiler().CCompiler() == nil {
			t.Skip("no C compiler")
		}
		exe := filepath.Join(t.TempDir(), "prog")
		var buildErr bytes.Buffer
		if ok, err := testBuild(m, exe, &buildErr); err != nil || !ok {
			t.Fatalf("build: %v\n%s", err, buildErr.String())
		}
		cmd := exec.Command(exe)
		cmd.Dir = root
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			t.Fatalf("run: %v\nstderr: %s", err, errOut.String())
		}
		check("native", out.String())
	})
}
