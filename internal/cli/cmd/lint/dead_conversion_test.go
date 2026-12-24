package lint_test

import (
	"os"
	"strings"
	"testing"
)

const deadConversionSrc = `fn main() -> Void {
    let xs = [10, 20, 30]
    let i: Int = 1
    let n = xs.len().toInt() || 0
    let a = xs[i.toUsize() || 0]
    let b = ((i & 0xffff) % 256).toU8() || 0
    let c = xs[(i & 3).toUsize() || 0]
    print("${n} ${a} ${b} ${c}")
}
`

func TestLintDeadConversionGolden(t *testing.T) {
	dir := module(t, "main.kg", deadConversionSrc)
	code, _, errOut := execute(t, "lint", dir)
	if code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errOut)
	}
	got := strings.ReplaceAll(errOut, dir, "<module>")
	const golden = "testdata/dead_conversion.golden"
	if os.Getenv("UPDATE") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("lint output changed (UPDATE=1 to accept):\n%s", got)
	}
}

func TestLintDeadConversionFix(t *testing.T) {
	dir := module(t, "main.kg", deadConversionSrc)
	if code, _, errOut := execute(t, "lint", "--fix", dir); code != 0 {
		t.Fatalf("fix exit = %d, stderr %q", code, errOut)
	}
	got := read(t, dir)
	for _, want := range []string{"let n = xs.count()", "let b = ((i & 0xffff) % 256).truncate[u8]()", "xs[(i & 3).toIndex()]", "xs[i.toUsize() || 0]"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q after --fix:\n%s", want, got)
		}
	}
}
