package driver_test

import (
	"bytes"
	"testing"

	"kigumi/internal/backend/vm"
	"kigumi/internal/toolchain/driver"
)

func TestDefaultThunkCapturesOnlyUsedEarlierParams(t *testing.T) {
	t.Parallel()
	const src = `
type R = resource {
    pub n Int
}

fn R.drop(move self) {
    print "drop ${self.n}"
}

fn gap(a: Int, b: Int, c: Int = b) -> Int {
    a * 100 + b * 10 + c
}

fn gapNonPrefix(a: Int, b: Int, c: Int, d: Int = c + b) -> Int {
    a * 1000 + b * 100 + c * 10 + d
}

fn constant(a: Int, b: Int, c: Int = 7) -> Int {
    a + b + c
}

fn take(a: Int, r: R, y: Int = r.n * 2) -> Int {
    a + y
}

print "${gap(1, 2)} ${gapNonPrefix(1, 2, 3)} ${gapNonPrefix(1, c: 3, b: 2)} ${constant(1, 2)}"
print "${take(1, R { n: 4 })}"
`
	a, err := driver.Analyze(editorModule(t, src))
	if err != nil {
		t.Fatal(err)
	}
	if a.Res.HasErrors() {
		t.Fatal(a.Res.Render())
	}
	var out, errOut bytes.Buffer
	if code, err := vm.Run(a.Prog, vm.Options{}, &out, &errOut); err != nil || code != 0 {
		t.Fatalf("run: %v code=%d stderr=%s", err, code, errOut.String())
	}
	const want = "122 1235 1235 10\ndrop 4\n9\n"
	if got := out.String(); got != want {
		t.Fatalf("stdout mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}
