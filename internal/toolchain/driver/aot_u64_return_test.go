package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"kigumi/internal/toolchain/driver"
)

func TestAotU64Return(t *testing.T) {
	t.Parallel()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	root := t.TempDir()
	src := `import mem from std/mem
import {LoadOrder} from std/atomic

const top: u64 = 0x7ffffffff000
static mut ticks: u64 = 9

fn limitConst() -> u64 { top }
fn lit(c: u64) -> u64 {
    match c {
        0 -> 5
        _ -> 7
    }
}
fn retFive() -> u64 { return 5 }
fn atomicTicks() -> u64 { unsafe { mem.atomicLoad(&ticks, LoadOrder.SeqCst) } }

fn main() {
    print "${limitConst()}"
    print "${lit(0)}"
    print "${lit(1)}"
    print "${retFive()}"
    print "${atomicTicks()}"
}
`
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(src), 0o644)
	std, _ := filepath.Abs("../../../std")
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
	out, err := exec.Command(exe).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	if want := "140737488351232\n5\n7\n5\n9\n"; string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
}
