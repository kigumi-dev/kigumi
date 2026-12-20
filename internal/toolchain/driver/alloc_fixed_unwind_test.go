package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"kigumi/internal/toolchain/driver"
)

const fixedUnwindSrc = `import array from std/array
import task from std/task

type Res = resource {
    pub id Int
}

fn Res.drop(move self) {
    let keep = "drop ${self.id}"
}

fn walk[const N: usize](xs: [Int; N]) -> Int {
    let mut s = 0
    for x in xs {
        s = s + x
    }
    s
}

fn pick[T: Copy, const N: usize](xs: [T; N], i: usize) -> T? {
    xs.get(i)
}

fn bump[const N: usize](xs: &mut [Int; N]) {
    xs[1] = xs[1] + 1
}

async fn worker(n: Int) -> Int {
    let rs = array.generate[Res, 4]((i: usize) => Res { id: n + (i.toInt() || 0) })
    let names = ["a${n}", "bb", "ccc"]
    let nums = [n, n + 1, n + 2, n + 3]
    let mut copy = nums
    bump(&mut copy)
    let wide = [n; 300]
    let src = Array.of("x", "y", "z")
    let strs = array.fromArray[String, 3](&src).unwrap()
    let mut total = 0
    for r in &rs {
        total = total + r.id
    }
    total + walk(nums) + (pick(copy, 1) || 0) + wide[299] + (names[1].len().toInt() || 0) + (strs[2].len().toInt() || 0)
}

async fn root() -> Int {
    let a = task.spawn(worker(1))
    let b = task.spawn(worker(2))
    (await a) + (await b)
}

let ex = task.currentThreadExecutor()
print "total ${ex.runToCompletion(root())}"
`

const fixedUnwindRange = 400

func TestFixedArrayUnwindSweepNative(t *testing.T) {
	t.Parallel()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"fixedunwind\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(fixedUnwindSrc), 0o644)
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "prog")
	var buildErr bytes.Buffer
	ok, err := driver.BuildWith(m, exe, &buildErr, driver.BuildOptions{CFlags: []string{"-DKIGUMI_FAULT_INJECT", "-DKIGUMI_RC_CHECK"}})
	if err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	faults := 0
	for n := 1; n <= fixedUnwindRange; n++ {
		cmd := exec.Command(exe)
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "KIGUMI_FAIL_ALLOC_AT="+strconv.Itoa(n))
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		exit := exitCodeOf(cmd.Run())
		if checkUnwindOutcome(t, n, exit, out.String(), errOut.String()) {
			faults++
		}
	}
	if faults < 20 {
		t.Errorf("only %d of %d allocation failures faulted the program", faults, fixedUnwindRange)
	}
}
