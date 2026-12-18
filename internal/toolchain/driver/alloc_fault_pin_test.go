package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"testing"

	"kigumi/internal/backend/vm"
	"kigumi/internal/toolchain/driver"
)

func TestFaultInjectionPinNewDropsTheMovedValue(t *testing.T) {
	t.Parallel()
	const src = `import ffi from std/ffi
import task from std/task
type Resource = resource { id Int }
fn Resource.drop(move self) { print "drop ${self.id}" }
async fn run() {
    let value = Resource { id: 1 }
    eprint "go"
    let _ = ffi.Pin.new(value)
}
async fn root() {
    let child = task.spawn(run())
    await child
}
task.currentThreadExecutor().runToCompletion(root())
`
	a, err := driver.Analyze(loadTryConstructorModule(t, src))
	if err != nil || a.Res.HasErrors() {
		t.Fatalf("analyze: %v\n%s", err, a.Res.Render())
	}
	for n := 1; n <= 6; n++ {
		var out, errOut bytes.Buffer
		code, err := vm.Run(a.Prog, vm.Options{FaultInjectAt: int64(n), FaultArmOnEprint: true}, &out, &errOut)
		if err != nil {
			t.Fatalf("vm: %v", err)
		}
		checkPanicDrop(t, "vm", n, code, out.String(), errOut.String())
	}
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	exe := buildFaultInjectable(t, src)
	for n := 1; n <= 6; n++ {
		cmd := exec.Command(exe)
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "KIGUMI_FAIL_ALLOC_ARM=1", "KIGUMI_FAIL_ALLOC_AT="+strconv.Itoa(n))
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		checkPanicDrop(t, "native", n, exitCodeOf(cmd.Run()), out.String(), errOut.String())
	}
}
