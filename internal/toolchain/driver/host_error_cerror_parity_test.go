package driver_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"kigumi/internal/toolchain/driver"
)

// ARG3-9(b): std/os host failures must reach the VM as ffi.CError just like
// the native ffi.lastError() path, while Files.read's UTF-8 rejection must
// stay a plain Error on both engines as String.fromBytes produces natively.
func TestHostErrorTypesMatchNative(t *testing.T) {
	badFile := filepath.Join(t.TempDir(), "bad-utf8.txt")
	if err := os.WriteFile(badFile, []byte{0xff, 0xfe, 0xfd}, 0o644); err != nil {
		t.Fatal(err)
	}
	src := fmt.Sprintf(`import error from std/error
import ffi from std/ffi
import fs from std/fs
import {Path} from std/path

fn report(e: Error) {
    match error.as[ffi.CError](&e) {
        Some(c) -> print "CError code=${c.code} text=${c.message()}"
        None -> print "plain ${e.message()}"
    }
}

match host.chdir("/no/such/kigumi-arg39") {
    Err(e) -> report(e)
    Ok(_) -> print "chdir unexpectedly succeeded"
}
match host.setEnv("", "x") {
    Err(e) -> report(e)
    Ok(_) -> print "setEnv unexpectedly succeeded"
}
match host.files().read(Path.fromString(%q).unwrap()) {
    Err(e) -> report(e)
    Ok(_) -> print "read unexpectedly succeeded"
}
`, badFile)
	const want = "CError code=2 text=No such file or directory\n" +
		"CError code=22 text=Invalid argument\n" +
		"plain invalid UTF-8\n"

	t.Run("vm", func(t *testing.T) {
		if got := runGeneratedVM(t, src, time.Minute); got != want {
			t.Errorf("vm: got %q, want %q", got, want)
		}
	})
	t.Run("native", func(t *testing.T) {
		if got := runGeneratedAOT(t, src, time.Minute); got != want {
			t.Errorf("native: got %q, want %q", got, want)
		}
	})
}

// stdinFailureSrc reads from stdin and reports the concrete error type, so a
// directory stdin (EISDIR on readAll, or the closed descriptor reported by
// readSome) must be an ffi.CError on both engines.
func stdinFailureSrc(call string) string {
	return fmt.Sprintf(`import error from std/error
import ffi from std/ffi
import time from std/time

match host.stdin().%s {
    Err(e) -> match error.as[ffi.CError](&e) {
        Some(c) -> print "CError code=${c.code} text=${c.message()}"
        None -> print "plain ${e.message()}"
    }
    Ok(_) -> print "unexpectedly succeeded"
}
`, call)
}

func TestStdinErrorTypesMatchNative(t *testing.T) {
	std, _ := filepath.Abs("../../../std")
	build := func(t *testing.T, src string) string {
		root := t.TempDir()
		os.MkdirAll(filepath.Join(root, "main"), 0o755)
		if err := os.WriteFile(filepath.Join(root, "main/main.kg"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Entry: "main/main.kg"})
		if err != nil {
			t.Fatal(err)
		}
		if testCompiler().CCompiler() == nil {
			return ""
		}
		exe := filepath.Join(t.TempDir(), "prog")
		var buildErr bytes.Buffer
		if ok, err := testBuild(m, exe, &buildErr); err != nil || !ok {
			t.Fatalf("build: %v\n%s", err, buildErr.String())
		}
		return exe
	}
	openStdin := func(t *testing.T, dir bool) *os.File {
		path := os.DevNull
		if dir {
			path = t.TempDir()
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}

	cases := []struct {
		name string
		call string
		dir  bool
		want string
	}{
		{"readAll_eisdir", "readAll()", true, "CError code=21 text=Is a directory\n"},
		{"readSome_closed", "readSome(time.Duration.millis(-1))", false, "CError code=0 text=stdin is closed\n"},
	}

	for _, tc := range cases {
		t.Run("vm/"+tc.name, func(t *testing.T) {
			m := generatedModule(t, stdinFailureSrc(tc.call))
			var out, errOut bytes.Buffer
			code, err := driver.RunWith(m, driver.RunOptions{Stdin: openStdin(t, tc.dir)}, &out, &errOut, []string{"main/main.kg"})
			if err != nil || code != 0 {
				t.Fatalf("vm: exit %d, err %v\n%s", code, err, errOut.String())
			}
			if out.String() != tc.want {
				t.Errorf("vm stdout = %q, want %q", out.String(), tc.want)
			}
		})
	}
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	for _, tc := range cases {
		t.Run("native/"+tc.name, func(t *testing.T) {
			exe := build(t, stdinFailureSrc(tc.call))
			cmd := exec.Command(exe)
			cmd.Dir = t.TempDir()
			cmd.Stdin = openStdin(t, tc.dir)
			var out, errOut bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errOut
			if err := cmd.Run(); err != nil {
				t.Fatalf("native: %v\nstderr: %s", err, errOut.String())
			}
			if out.String() != tc.want {
				t.Errorf("native stdout = %q, want %q", out.String(), tc.want)
			}
		})
	}
}
