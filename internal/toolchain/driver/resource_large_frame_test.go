package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

const largeFrameSrc = `fn work(n: usize) -> Int {
    let mut a = [1; 262144]
    a[n] = 5
    a[7]
}

fn small(n: usize) -> Int {
    let mut a = [1; 1024]
    a[n] = 5
    a[7]
}

let total = work(3) + small(2)
print "${total}"
`

func TestHostedWarnsAboutAMegabyteFrame(t *testing.T) {
	t.Parallel()
	out := checkStrict(t, largeFrameSrc, false, 0)
	if !strings.Contains(out, "W1415") || !strings.Contains(out, "`work`") {
		t.Fatalf("a 2 MiB array local wants the large-frame warning, got:\n%s", out)
	}
	if strings.Contains(out, "`small`") || strings.Contains(out, "error") {
		t.Fatalf("only the large frame is reported, and only as a warning:\n%s", out)
	}
}

func TestStrictBudgetRejectsALargeFrame(t *testing.T) {
	t.Parallel()
	out := checkStrict(t, largeFrameSrc, true, 512)
	if !strings.Contains(out, "E1412") {
		t.Fatalf("a 2 MiB frame is over a 512 KiB strict budget, got:\n%s", out)
	}
}

func TestFreestandingWarnsAtAQuarterOfAMegabyte(t *testing.T) {
	t.Parallel()
	target, err := buildconfig.ParseTarget(testCompiler(), "x86_64-freestanding", "none")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"fs\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte("export(C) {\n    pub fn work(k: usize) -> i64 {\n        let mut a = [1; 65536]\n        a[k % 65536] = 7\n        a[k % 65536] + a[65535]\n    }\n}\n"), 0o644)
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	res, err := driver.Check(m)
	if err != nil {
		t.Fatal(err)
	}
	if out := res.Render(); !strings.Contains(out, "W1416") || !strings.Contains(out, "no stack-overflow check") {
		t.Fatalf("a 512 KiB frame on a target without an overflow check wants W1416, got:\n%s", out)
	}
}
