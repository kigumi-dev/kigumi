package driver_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

const fsSymlinkSrc = `import fs from std/fs
import {Path} from std/path

fn at(name: String) -> Path! {
    Path.fromString(name)
}

fn main() -> Void! {
    let files = host.files()
    files.writeText(at("a")?, "hello")?

    let la = files.lstat(at("a")?)?
    print "a=${la.kind is fs.Kind.Regular}"
    let sb = files.stat(at("b")?)?
    print "bstat=${sb.kind is fs.Kind.Regular}"
    let lb = files.lstat(at("b")?)?
    print "b=${lb.kind is fs.Kind.Symlink} ${lb.size}"
    let target = files.readLink(at("b")?)?
    print "target=${target.toString()}"
    print "same=${files.sameFile(at("a")?, at("b")?)?}"
    let ra = files.realpath(at("a")?)?
    let rb = files.realpath(at("b")?)?
    print "real=${ra.toString() == rb.toString()}"
    match files.readLink(at("a")?) {
        Ok(_) -> print "linkRegular=ok"
        Err(_) -> print "linkRegular=err"
    }

    let ld = files.lstat(at("d")?)?
    print "dangling=${ld.kind is fs.Kind.Symlink} ${ld.size}"
    let danglingTarget = files.readLink(at("d")?)?
    print "danglingTarget=${danglingTarget.toString()}"
    match files.realpath(at("d")?) {
        Ok(_) -> print "danglingReal=ok"
        Err(e) -> print "danglingReal=err ${e.message()}"
    }
    match files.sameFile(at("d")?, at("missing")?) {
        Ok(_) -> print "danglingSame=ok"
        Err(e) -> print "danglingSame=err ${e.message()}"
    }
    match files.lstat(at("missing")?) {
        Ok(_) -> print "missing=ok"
        Err(e) -> print "missing=err ${e.message()}"
    }
}
`

// TestFilesSymlinkAwarePaths checks lstat/readLink/realpath/sameFile against a
// real symlink, a dangling symlink, and a missing name.
func TestFilesSymlinkAwarePaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("a", filepath.Join(dir, "b")); err != nil {
		t.Skipf("symlink unsupported here: %v", err)
	}
	if err := os.Symlink("missing", filepath.Join(dir, "d")); err != nil {
		t.Skipf("symlink unsupported here: %v", err)
	}
	m := loadTryConstructorModule(t, fsSymlinkSrc)
	want := strings.Join([]string{
		"a=true",
		"bstat=true",
		"b=true 1",
		"target=a",
		"same=true",
		"real=true",
		"linkRegular=err",
		"dangling=true 7",
		"danglingTarget=missing",
		"danglingReal=err No such file or directory",
		"danglingSame=err No such file or directory",
		"missing=err No such file or directory",
	}, "\n") + "\n"
	t.Run("vm", func(t *testing.T) {
		var out, errOut strings.Builder
		code, err := driver.RunWith(m, driver.RunOptions{Cwd: dir}, &out, &errOut, nil)
		if err != nil || code != 0 {
			t.Fatalf("vm: err %v exit %d\nstderr: %s", err, code, errOut.String())
		}
		if got := out.String(); got != want {
			t.Fatalf("vm stdout = %q, want %q", got, want)
		}
	})
	t.Run("native", func(t *testing.T) {
		exe := buildProgram(t, fsSymlinkSrc)
		cmd := exec.Command(exe)
		cmd.Dir = dir
		var out, errOut strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			t.Fatalf("run: %v\nstderr: %s", err, errOut.String())
		}
		if got := out.String(); got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})
}
