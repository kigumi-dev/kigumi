package driver_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

const asyncFrameSrc = `import task from std/task

async fn big() -> Int {
    let mut a = [1; %d]
    await task.yieldNow()
    a[3] = 5
    await task.yieldNow()
    a[3] + a[%d - 1]
}

async fn root() -> Int {
    let t = task.spawn(big())
    let u = task.spawn(big())
    (await t) + (await u)
}

print "r ${task.threadPoolExecutor(2).runToCompletion(root())}"
`

// A poll that holds an array past the guard window must probe its frame, or the overflow is a SIGSEGV.
func TestAsyncFrameOverflowIsAPanic(t *testing.T) {
	t.Parallel()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	for _, c := range []struct {
		n        int
		out, err string
		exit     int
	}{{1000000, "r 12\n", "", 0}, {2000000, "", "panic: stack overflow", 2}} {
		root := t.TempDir()
		os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"asyncframe\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
		os.WriteFile(filepath.Join(root, "main.kg"), []byte(fmt.Sprintf(asyncFrameSrc, c.n, c.n)), 0o644)
		std, _ := filepath.Abs("../../../std")
		m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
		if err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(t.TempDir(), "prog")
		var buildErr bytes.Buffer
		if ok, err := driver.BuildWith(m, exe, &buildErr, driver.BuildOptions{}); err != nil || !ok {
			t.Fatalf("build: %v\n%s", err, buildErr.String())
		}
		cmd := exec.Command(exe)
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		exit := exitCodeOf(cmd.Run())
		if out.String() != c.out || !strings.HasPrefix(errOut.String(), c.err) || exit != c.exit {
			t.Errorf("%d elements: exit %d, stdout %q, stderr %q; want exit %d, %q, %q", c.n, exit, out.String(), errOut.String(), c.exit, c.out, c.err)
		}
	}
}
