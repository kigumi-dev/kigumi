package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"kigumi/internal/backend/vm"
	"kigumi/internal/toolchain/driver"
)

const fixedMoveDropSource = `import array from std/array
import task from std/task
type Item = resource { id Int }
fn Item.drop(move self) { print "drop ${self.id}" }
async fn worker() {
    let mut source = Array.empty[Item]()
    source.push(Item { id: 1 })
    eprint "go"
    let fixed = array.fromArrayMove[Item, 1](source).unwrap()
    print "kept ${fixed[0].id}"
}
async fn root() {
    let child = task.spawn(worker())
    await child
}
task.currentThreadExecutor().runToCompletion(root())
`

func TestFromArrayMoveDropsOnOptionAllocationFailure(t *testing.T) {
	for _, count := range []int{1, 2} {
		t.Run(strconv.Itoa(count), func(t *testing.T) { fixedMoveDropsOnFault(t, count) })
	}
}

func fixedMoveDropsOnFault(t *testing.T, count int) {
	source, drops := fixedMoveDropSource, "drop 1\n"
	if count == 2 {
		source = strings.Replace(source, "source.push(Item { id: 1 })", "source.push(Item { id: 1 })\n    source.push(Item { id: 2 })", 1)
		source = strings.Replace(source, "[Item, 1]", "[Item, 2]", 1)
		drops = "drop 2\ndrop 1\n"
	}
	a, err := driver.Analyze(loadTryConstructorModule(t, source))
	if err != nil || a.Res.HasErrors() {
		t.Fatalf("analyze: %v\n%s", err, a.Res.Render())
	}
	check := func(backend string, n, code int, out, errOut string) {
		t.Helper()
		if n == 0 {
			if code != 0 || out != "kept 1\n"+drops || errOut != "go\n" {
				t.Errorf("%s control did not keep and drop the value once: code=%d out=%q err=%q", backend, code, out, errOut)
			}
			return
		}
		if code != 2 || !strings.HasSuffix(errOut, "panic: out of memory\n") || out != drops {
			t.Errorf("%s N=%d did not drop each moved resource once: code=%d out=%q err=%q", backend, n, code, out, errOut)
		}
	}
	for n := 0; n <= 3; n++ {
		var out, errOut bytes.Buffer
		code, err := vm.Run(a.Prog, vm.Options{FaultInjectAt: int64(n), FaultArmOnEprint: true}, &out, &errOut)
		if err != nil {
			t.Fatal(err)
		}
		check("vm", n, code, out.String(), errOut.String())
	}
	if testCompiler().CCompiler() == nil {
		t.Fatal("native compiler unavailable")
	}
	exe := buildFaultInjectable(t, source)
	for n := 0; n <= 3; n++ {
		cmd := exec.Command(exe)
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "KIGUMI_FAIL_ALLOC_ARM=1", "KIGUMI_FAIL_ALLOC_AT="+strconv.Itoa(n))
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		check("native", n, exitCodeOf(cmd.Run()), out.String(), errOut.String())
	}
}
