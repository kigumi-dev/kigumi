//go:build unix

package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"kigumi/internal/toolchain/driver"
)

// The probes run in a child of the test binary: the umask and a removed PATH
// are process-wide, and the VM host keeps its working directory in the same
// kind of state, so neither may leak into the other tests.
const (
	vmFSRootEnv = "KIGUMI_VM_FS_ROOT"
	vmFSOutEnv  = "KIGUMI_VM_FS_OUT"

	vmPathRootEnv = "KIGUMI_VM_PATH_ROOT"
	vmPathOutEnv  = "KIGUMI_VM_PATH_OUT"
)

// vmFSHostSrc checks the file system and working-directory answers that used
// to differ from native: a new append file's mode, the error for a directory
// size, and cwd after its directory is removed.
const vmFSHostSrc = `import fs from std/fs
import {Path} from std/path

fn main() -> Void {
    let files = host.files()
    let app = Path.fromString("appmode.txt").unwrap()
    let handle = files.append(app).unwrap()
    handle.close().unwrap()
    match files.stat(app) {
        Ok(st) -> print "append-mode:${st.mode}"
        Err(e) -> print "append-err:${e.message()}"
    }
    match files.size(Path.fromString(".").unwrap()) {
        Ok(n) -> print "dir-size:${n}"
        Err(e) -> print "dir-size-err:${e.message()}"
    }
    let gone = Path.fromString("gone").unwrap()
    files.mkdir(gone).unwrap()
    let base = Path.fromString(host.cwd()).unwrap()
    host.chdir("gone").unwrap()
    print "cwd-before-empty:${host.cwd() == ""}"
    files.removeDir(base.join(gone)).unwrap()
    print "cwd-after-empty:${host.cwd() == ""}"
}
`

const vmFSHostWant = "append-mode:436\ndir-size-err:Invalid argument\ncwd-before-empty:false\ncwd-after-empty:true\n"

// vmPathSrc checks execvp's default search path: native finds the command
// with no PATH in the environment, so the VM must too.
const vmPathSrc = `import shell from std/shell

fn main() -> Void {
    match ($"echo hi" |> shell.capture(host.shell())) {
        Ok(r) -> print "ok:${r.stdout.len()}"
        Err(e) -> print "err:${e.message()}"
    }
}
`

const vmPathWant = "ok:3\n"

func writeProbeModule(t *testing.T, root, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"probe\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runProbeChild runs the named test from a fresh copy of the test binary and
// returns the stdout it wrote to out. A probe failure surfaces through the
// child's stderr.
func runProbeChild(t *testing.T, name string, env []string, out string) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+name+"$", "-test.count=1")
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("vm probe: %v\n%s", err, stderr.String())
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("vm probe output: %v\n%s", err, stderr.String())
	}
	return string(data)
}

// runProbeVM is the child side of a probe: it runs main.kg under the VM from
// a fresh working directory and writes its stdout to out.
func runProbeVM(t *testing.T, root, out string) {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, errOut bytes.Buffer
	code, runErr := driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, &stdout, &errOut, []string{"main.kg"})
	if runErr != nil || code != 0 {
		t.Fatalf("vm: err %v exit %d\nstderr: %s", runErr, code, errOut.String())
	}
	if err := os.WriteFile(out, stdout.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// buildProbe builds the probe module natively, skipping when no C compiler is
// available.
func buildProbe(t *testing.T, root string) string {
	t.Helper()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler; native comparison not possible")
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std"})
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "prog")
	var buildErr bytes.Buffer
	if ok, err := testBuild(m, exe, &buildErr); err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	return exe
}

// runWithUmask runs exe under a shell that sets the umask the test process
// must not change.
func runWithUmask(t *testing.T, exe string) string {
	t.Helper()
	cmd := exec.Command("sh", "-c", "umask 0002; exec \"$0\"", exe)
	cmd.Dir = filepath.Dir(exe)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("native probe: %v\n%s", err, errOut.String())
	}
	return out.String()
}

func runProgram(t *testing.T, exe string, env []string) string {
	t.Helper()
	cmd := exec.Command(exe)
	cmd.Env = env
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("native probe: %v\n%s", err, errOut.String())
	}
	return out.String()
}

func withoutEnv(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, prefix) {
			out = append(out, kv)
		}
	}
	return out
}

// TestVMHostFileSystemParity pins three VM/native answers that used to
// diverge: append's creation mode, Files.size on a directory, and Host.cwd
// after its directory is removed.
func TestVMHostFileSystemParity(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("unix file modes and umask")
	}
	if root := os.Getenv(vmFSRootEnv); root != "" {
		// 0022 would hide the append-mode bug: group write survives only a
		// umask with that bit clear.
		syscall.Umask(0o002)
		runProbeVM(t, root, os.Getenv(vmFSOutEnv))
		return
	}
	root := t.TempDir()
	writeProbeModule(t, root, vmFSHostSrc)

	out := filepath.Join(t.TempDir(), "vm.out")
	env := append(os.Environ(), vmFSRootEnv+"="+root, vmFSOutEnv+"="+out)
	if got := runProbeChild(t, "TestVMHostFileSystemParity", env, out); got != vmFSHostWant {
		t.Fatalf("vm output:\n%q\nwant:\n%q", got, vmFSHostWant)
	}
	if native := runWithUmask(t, buildProbe(t, root)); native != vmFSHostWant {
		t.Fatalf("native output:\n%q\nwant:\n%q", native, vmFSHostWant)
	}
}

// TestVMShellPathUnsetParity runs echo with no PATH: execvp falls back to its
// default search path, so both engines must find it.
func TestVMShellPathUnsetParity(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("execvp default path")
	}
	if root := os.Getenv(vmPathRootEnv); root != "" {
		runProbeVM(t, root, os.Getenv(vmPathOutEnv))
		return
	}
	root := t.TempDir()
	writeProbeModule(t, root, vmPathSrc)

	out := filepath.Join(t.TempDir(), "vm.out")
	env := append(withoutEnv(os.Environ(), "PATH"), vmPathRootEnv+"="+root, vmPathOutEnv+"="+out)
	if got := runProbeChild(t, "TestVMShellPathUnsetParity", env, out); got != vmPathWant {
		t.Fatalf("vm output:\n%q\nwant:\n%q", got, vmPathWant)
	}
	if native := runProgram(t, buildProbe(t, root), withoutEnv(os.Environ(), "PATH")); native != vmPathWant {
		t.Fatalf("native output:\n%q\nwant:\n%q", native, vmPathWant)
	}
}
