package driver_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kigumi/internal/toolchain/driver"
)

func loadReportingFixture(t *testing.T) *driver.Module {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.kg"), []byte(`import test from std/test

test "ok one" {
    if 1 != 1 {
        fail test.failure("unreachable")
    }
}

test "bad one" {
    fail test.failure("boom")
}
`), 0o644)
	m, err := driver.LoadModule(dir, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Test: true})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestRunTestsForwardsVMOptions checks that RunTestsWith and
// RunTestsReportingWith pass SecretSan/FaultInjectAt through to the VM.
func TestRunTestsForwardsVMOptions(t *testing.T) {
	t.Parallel()
	std, _ := filepath.Abs("../../../std")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.kg"), []byte(`import test from std/test

test "alloc" {
    let xs = Array.of(1, 2, 3)
    if xs.len() != 3 {
        fail test.failure("bad length")
    }
}
`), 0o644)
	m, err := driver.LoadModule(dir, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Test: true})
	if err != nil {
		t.Fatal(err)
	}
	runBoth := func(mod *driver.Module, opts driver.RunOptions) (int, int, error) {
		var out, errOut bytes.Buffer
		code, err := driver.RunTestsWith(mod, opts, &out, &errOut)
		if err != nil {
			return code, 0, err
		}
		code2, err2 := driver.RunTestsReportingWith(mod, driver.TestRunOptions{RunOptions: opts}, &out, &errOut)
		return code, code2, err2
	}
	if code, code2, err := runBoth(m, driver.RunOptions{}); err != nil || code != 0 || code2 != 0 {
		t.Fatalf("plain tests: codes %d/%d err %v", code, code2, err)
	}
	code, code2, err := runBoth(m, driver.RunOptions{FaultInjectAt: 1})
	if err != nil {
		t.Fatalf("fault-injected tests returned hard error: %v", err)
	}
	if code == 0 || code2 == 0 {
		t.Fatalf("FaultInjectAt was dropped: codes %d/%d, want both failing", code, code2)
	}

	// A secret-dependent branch fails only when SecretSan reaches the VM.
	secretDir := t.TempDir()
	os.WriteFile(filepath.Join(secretDir, "main.kg"), []byte(`import secret from std/secret
import test from std/test

fn secretSeven() -> u64 {
    let mut t: [u64; 4] = [0; 4]
    _ = t.set(2, 7)
    secret.ctLookupU64(&t, secret.SecretIndex[4].from(secret.SecretU32.classify(2)))
}

test "filter" {
    let x = secretSeven()
    let ys = Array.of[u64](1, 7, 3).filter((v: &u64) => v == x)
    if ys.len() != 1 {
        fail test.failure("bad filter")
    }
}
`), 0o644)
	sm, err := driver.LoadModule(secretDir, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Test: true})
	if err != nil {
		t.Fatal(err)
	}
	if code, code2, err := runBoth(sm, driver.RunOptions{}); err != nil || code != 0 || code2 != 0 {
		t.Fatalf("plain secret test: codes %d/%d err %v", code, code2, err)
	}
	code, code2, err = runBoth(sm, driver.RunOptions{SecretSan: true})
	if err != nil {
		t.Fatalf("SecretSan tests returned hard error: %v", err)
	}
	if code == 0 || code2 == 0 {
		t.Fatalf("SecretSan was dropped: codes %d/%d, want both failing", code, code2)
	}
}

func TestRunTestsReportingWithList(t *testing.T) {
	t.Parallel()
	m := loadReportingFixture(t)
	var out, errOut bytes.Buffer
	code, err := driver.RunTestsReportingWith(m, driver.TestRunOptions{List: true}, &out, &errOut)
	if err != nil || code != 0 {
		t.Fatalf("list: code=%d err=%v stderr=%s", code, err, errOut.String())
	}
	if !strings.Contains(out.String(), `main::"ok one"`) || !strings.Contains(out.String(), `main::"bad one"`) {
		t.Fatalf("list output missing a stable id:\n%s", out.String())
	}
}

func TestRunTestsReportingWithFilterAndFailure(t *testing.T) {
	t.Parallel()
	m := loadReportingFixture(t)
	var out, errOut bytes.Buffer
	code, err := driver.RunTestsReportingWith(m, driver.TestRunOptions{Filter: "bad"}, &out, &errOut)
	if err != nil {
		t.Fatalf("filter: err=%v", err)
	}
	if code != 1 {
		t.Fatalf("filter: code=%d, want 1 (the filtered test fails)", code)
	}
	if strings.Contains(out.String(), "ok one") {
		t.Fatalf("filter leaked the non-matching test:\n%s", out.String())
	}
}

func TestRunTestsReportingWithSuiteTimeoutSkipsRest(t *testing.T) {
	t.Parallel()
	m := loadReportingFixture(t)
	var out, errOut bytes.Buffer
	code, err := driver.RunTestsReportingWith(m, driver.TestRunOptions{SuiteTimeout: time.Nanosecond}, &out, &errOut)
	if err != nil {
		t.Fatalf("suite timeout: err=%v", err)
	}
	if code != 1 {
		t.Fatalf("suite timeout: code=%d, want 1 (a run that skipped tests is not green)", code)
	}
	if strings.Count(out.String(), "SKIP ") != 2 {
		t.Fatalf("want both tests skipped:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "FAIL: 0 passed, 0 failed, 2 skipped") {
		t.Fatalf("summary must not say ok when the exit code is 1:\n%s", out.String())
	}
}
