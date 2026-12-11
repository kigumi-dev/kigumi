package repl_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/cli/clitest"
)

func stdRoot(t *testing.T) string {
	t.Helper()
	p, _ := filepath.Abs("../../../../std")
	return p
}

func withStdin(t *testing.T, src string) {
	t.Helper()
	old := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(src); err != nil {
		t.Fatal(err)
	}
	w.Close()
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old; r.Close() })
}

func TestReplStdinCells(t *testing.T) {
	withStdin(t, "let x = 1\nprint \"${x + 1}\"\n")
	code, out, errOut := clitest.Execute(t, "--std", stdRoot(t), "repl", "-s")
	if code != 0 || out != "2\n" || strings.Contains(errOut, "error[") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestReplCommand(t *testing.T) {
	code, out, errOut := clitest.Execute(t, "--std", stdRoot(t), "repl", "-c", `print "ok"`)
	if code != 0 || out != "ok\n" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestReplStdinFailureStops(t *testing.T) {
	withStdin(t, "let x = 1\nprint \"${x}\"\nexit 7\n")
	code, out, _ := clitest.Execute(t, "--std", stdRoot(t), "repl", "-s")
	if code != 7 || out != "1\n" {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

// Cells that load std packages one after another shift the entity numbering; a std static must follow its key.
func TestReplStdStaticSurvivesLazyStdLoading(t *testing.T) {
	withStdin(t, "static mut n: Int = 1\nunsafe { n = 5 }\nimport text from std/text\nprint \"${text.lines(\"a\\nb\").len()}\"\nimport sha256 from std/crypto/sha256\nimport hex from std/encoding/hex\nprint hex.encode(sha256.sum(b\"abc\"))\nprint \"${unsafe { n }}\"\nexit 7\n")
	code, out, errOut := clitest.Execute(t, "--std", stdRoot(t), "repl", "-s")
	const want = "2\nba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad\n5\n"
	if code != 7 || out != want || strings.Contains(errOut, "incompatible") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestReplUserStaticRedefinitionIsRejected(t *testing.T) {
	withStdin(t, "static n: Int = 1\nprint \"${n}\"\nstatic n: String = \"x\"\nprint \"${n}\"\n")
	code, out, errOut := clitest.Execute(t, "--std", stdRoot(t), "repl", "-s")
	if code == 0 || out != "1\n" || !strings.Contains(errOut, "`n` is already declared") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
}
