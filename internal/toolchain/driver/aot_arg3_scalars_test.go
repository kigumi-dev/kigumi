package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/driver"
)

// TestAotCValueDefinedScalarRoundTrip: `ffi.CValue` of a defined Bool/Char
// must round-trip through the same small C slot its layout allocates; the
// old `ptr` path truncated the flag to an empty String (ARG3-1).
func TestAotCValueDefinedScalarRoundTrip(t *testing.T) {
	t.Parallel()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	root := t.TempDir()
	src := `import ffi from std/ffi

type Flag = Bool
type MyChar = Char

fn main() {
    let f = ffi.CValue.new[Flag](Flag(true))
    let seenFlag: Flag = f.get()
    f.set(&Flag(false))
    let seenFlag2: Flag = f.get()

    let c = ffi.CValue.new[MyChar](MyChar('A'))
    let seenChar: MyChar = c.get()
    c.set(&MyChar('z'))
    let seenChar2: MyChar = c.get()

    print "${seenFlag.value} ${seenFlag2.value}"
    print "${seenChar.value} ${seenChar2.value}"
}
`
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"cvaluedefined\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	exe := buildAndRun(t, root)
	out, err := exec.Command(exe).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	if want := "true false\nA z\n"; string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

// TestAotExportWideStaticKeepsFullValue: a u128/i128 export(C) initializer
// beyond 64 bits must reach the native global intact (ARG3-5).
func TestAotExportWideStaticKeepsFullValue(t *testing.T) {
	t.Parallel()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	root := t.TempDir()
	src := `export(C) {
    @linkName("kigumi_mask")
    pub static mask: u128 = 18446744073709551616

    @linkName("kigumi_floor")
    pub static floor: i128 = -170141183460469231731687303715884105728
}

fn main() {
    let m: u128 = mask
    let f: i128 = floor
    print "${m}"
    print "${f}"
}
`
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"widestatic\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	exe := buildAndRun(t, root)
	out, err := exec.Command(exe).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	want := "18446744073709551616\n-170141183460469231731687303715884105728\n"
	if string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

// TestAotForeignStaticStoreReleasesBox: each assignment to a non-direct
// extern(C) static consumes an owned box; under the RC checker the program
// must end with no live objects (ARG3-12).
func TestAotForeignStaticStoreReleasesBox(t *testing.T) {
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	root := t.TempDir()
	src := `import ffi from std/ffi

extern(C) {
    static mut sink: *const u8
}

fn main() {
    let mut i = 0
    for i < 1000 {
        unsafe { sink = ffi.null() }
        i = i + 1
    }
    print "ok"
}
`
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"staticstore\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	helper := filepath.Join(root, "helper.c")
	os.WriteFile(helper, []byte("const unsigned char *sink = 0;\n"), 0o644)
	t.Setenv("KIGUMI_CFLAGS", "-DKIGUMI_RC_CHECK "+helper)
	exe := buildAndRun(t, root)
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "KIGUMI_LIVE_REPORT=1")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v\n%s", err, stderr.String())
	}
	if want := "ok\n"; stdout.String() != want {
		t.Errorf("got %q, want %q", stdout.String(), want)
	}
	live := nativeLiveLine.FindStringSubmatch(stderr.String())
	if live == nil {
		t.Fatalf("no kigumi-live report:\n%s", stderr.String())
	}
	if live[1] != "0" {
		t.Errorf("%s objects live at exit, want 0", live[1])
	}
}

// buildAndRun loads root with the host compiler, builds prog and returns its path.
func buildAndRun(t *testing.T, root string) string {
	t.Helper()
	std, err := filepath.Abs("../../../std")
	if err != nil {
		t.Fatal(err)
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "prog")
	var buildErr bytes.Buffer
	ok, err := testBuild(m, exe, &buildErr)
	if err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	return exe
}
