package explain_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func TestExplainCode(t *testing.T) {
	code, out, _ := clitest.Execute(t, "explain")
	if code != 0 || !strings.Contains(out, "E100") {
		t.Fatalf("explain with no argument must list the codes: exit %d\n%s", code, out)
	}
	code, out, _ = clitest.Execute(t, "explain", "E100")
	if code != 0 || out == "" {
		t.Fatalf("explain E100: exit %d\n%s", code, out)
	}
	code, _, errOut := clitest.Execute(t, "explain", "E9999999")
	if code == 0 || !strings.Contains(errOut, "unknown diagnostic code") {
		t.Fatalf("explain with an unknown code must fail: exit %d\n%s", code, errOut)
	}
}

func TestExplainFnOpSummary(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "main"), 0o755)
	file := filepath.Join(dir, "main", "main.kg")
	os.WriteFile(file, []byte(`
type Box = { n String }

fn allocating() {
    let b = Box { n: "x" }
}

fn quiet() {}
`), 0o644)

	code, out, errOut := clitest.Execute(t, "--std", std, "explain", "--fn", "main.allocating", file)
	if code != 0 || !strings.Contains(out, "may allocate") {
		t.Fatalf("explain --fn on an allocating function: exit %d\n%s%s", code, out, errOut)
	}

	for _, fn := range []string{"std/array.join", "std/text.lines"} {
		code, out, errOut = clitest.Execute(t, "--std", std, "explain", "--fn", fn, file)
		if code != 0 || !strings.Contains(out, "may allocate") {
			t.Fatalf("explain --fn on %s, which the module never names: exit %d\n%s%s", fn, code, out, errOut)
		}
	}

	if runtime.GOARCH == "amd64" {
		code, out, errOut = clitest.Execute(t, "--std", std, "explain", "--fn", "std/crypto/sha256.hwKernel", file)
		if code != 0 || !strings.Contains(out, "@unsafeGuarantee(pure)") || !strings.Contains(out, "Safety: the range is checked") {
			t.Fatalf("explain --fn on a function with @unsafeGuarantee(pure): exit %d\n%s%s", code, out, errOut)
		}
	}

	code, out, errOut = clitest.Execute(t, "--std", std, "explain", "--fn", "main.quiet", file)
	if code != 0 || !strings.Contains(out, "no operation in this closed vocabulary") {
		t.Fatalf("explain --fn on a quiet function: exit %d\n%s%s", code, out, errOut)
	}

	isr := filepath.Join(dir, "isr", "main.kg")
	os.MkdirAll(filepath.Dir(isr), 0o755)
	os.WriteFile(isr, []byte("export(interrupt) {\n    pub fn tick() {}\n}\n"), 0o644)
	code, out, errOut = clitest.Execute(t, "--std", std, "explain", "--fn", "main.tick", isr)
	if code != 0 || !strings.Contains(out, "interrupt handler, checked under the root common configuration") || !strings.Contains(out, "permits: no MMIO or synchronization operation") || !strings.Contains(out, "root limit: no MMIO") {
		t.Fatalf("explain --fn on a handler must show its resolved permissions: exit %d\n%s%s", code, out, errOut)
	}

	code, _, errOut = clitest.Execute(t, "--std", std, "explain", "--fn", "main.missing", file)
	if code == 0 || !strings.Contains(errOut, "no function") {
		t.Fatalf("explain --fn on an unknown name must fail: exit %d\n%s", code, errOut)
	}

	code, _, errOut = clitest.Execute(t, "--std", std, "explain", "--fn", "main.quiet")
	if code == 0 || !strings.Contains(errOut, "--fn needs exactly one") {
		t.Fatalf("explain --fn without a module argument must fail: exit %d\n%s", code, errOut)
	}
}

func TestExplainFnStarDumpsEverySummaryAsJSON(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "main"), 0o755)
	file := filepath.Join(dir, "main", "main.kg")
	os.WriteFile(file, []byte(`
pub fn applyTo(x: Int, f: fn(Int) -> Int) -> Int {
    f(x)
}
`), 0o644)

	code, out, errOut := clitest.Execute(t, "--std", std, "explain", "--fn", "*", file)
	if code != 0 {
		t.Fatalf("explain --fn *: exit %d\n%s%s", code, out, errOut)
	}
	var all map[string]struct {
		Conditional []struct{ Kind, Name string } `json:"conditional"`
	}
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		t.Fatalf("explain --fn * must print JSON: %v\n%.200s", err, out)
	}
	if c := all["main.applyTo"].Conditional; len(c) != 1 || c[0].Name != "f" {
		t.Fatalf("main.applyTo must carry the call of `f` as a condition: %+v", c)
	}
	if _, ok := all["std/array.Array.get"]; !ok {
		t.Fatal("methods are keyed pkg.Owner.Name, so Array.get must not collapse into another get")
	}

	code, out, _ = clitest.Execute(t, "--std", std, "explain", "--fn", "main.applyTo", file)
	if code != 0 || !strings.Contains(out, "conditional: calls parameter `f`") {
		t.Fatalf("explain --fn must print the condition: exit %d\n%s", code, out)
	}
}
