package doc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kigumi/internal/cli/clitest"
)

func docSnippetModule(t *testing.T, comment string) (string, string) {
	t.Helper()
	std, _ := filepath.Abs("../../../../std")
	root := t.TempDir()
	clitest.WriteFiles(t, root, map[string]string{
		"mod.kg":     "Module { name: \"example\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"lib/lib.kg": "/// " + strings.ReplaceAll(strings.TrimSuffix(comment, "\n"), "\n", "\n/// ") + "\npub fn answer() -> Int { 42 }\n",
	}, time.Now())
	return std, root
}

func TestDocChecksAnnotatedSnippets(t *testing.T) {
	std, root := docSnippetModule(t,
		"```kigumi compile\nimport {answer} from example/lib\nlet value: Int = answer()\n```\n"+
			"```kigumi run\nimport {answer} from example/lib\nprint \"${answer()}\"\n```\n```text stdout\n42\n```\n"+
			"```kigumi compile-fail E400\nlet value: Int = \"wrong\"\n```\n")
	outDir := filepath.Join(t.TempDir(), "site")
	code, _, errOut := clitest.Execute(t, "--std", std, "doc", "--check-snippets", "--html", "-o", outDir, root)
	if code != 0 || !strings.Contains(errOut, "checked 3 documentation snippets") {
		t.Fatalf("doc: exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(outDir, "index.html")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "__kigumi_doc__")); !os.IsNotExist(err) {
		t.Fatalf("snippet wrote into source tree: %v", err)
	}
}

func TestDocSnippetFailurePreservesPublishedSite(t *testing.T) {
	for _, tc := range []struct{ name, mode, source, want string }{
		{"type", "compile", "let value: Int = \"wrong\"", "does not compile"},
		{"unexpected-success", "compile-fail E400", "let value: Int = 42", "expected exactly errors"},
		{"wrong-error", "compile-fail E100", "let value: Int = \"wrong\"", "expected exactly errors"},
		{"extra-error", "compile-fail E400", "let value: Int = \"wrong\"\nlet other = missing", "expected exactly errors"},
		{"dependency", "compile-fail E102", "import missing from example/missing", "dependency could not be loaded"},
		{"parse-error", "compile-fail E2199", "fn broken(", "must parse"},
		{"stdout", "run", "print \"actual\"", "stdout mismatch"},
		{"host", "run", "print host.cwd()", "not available at compile time"},
		{"exit", "run", "host.exit(0)", "not available at compile time"},
		{"files", "run", "import {Path} from std/path\nlet exists = host.files().exists(Path.fromString(\".\")?)", "not available at compile time"},
		{"network", "run", "let conn = host.net().connect(\"127.0.0.1\", 1)?", "not available at compile time"},
		{"signals", "run", "let signals = host.signals()", "not available at compile time"},
		{"clock", "run", "import time from std/time\nlet now = time.now()", "not available at compile time"},
		{"loop", "run", "for {}", "step limit"},
		{"output", "run", "for i in 0..10000 { print \"123456789\" }", "output exceeds 64 KiB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			comment := "```kigumi " + tc.mode + "\n" + tc.source + "\n```\n"
			if tc.mode == "run" {
				comment += "```text stdout\n```\n"
			}
			std, root := docSnippetModule(t, comment)
			outDir := t.TempDir()
			marker := filepath.Join(outDir, "index.html")
			if err := os.WriteFile(marker, []byte("previous publication"), 0o644); err != nil {
				t.Fatal(err)
			}
			code, out, errOut := clitest.Execute(t, "--std", std, "doc", "--check-snippets", "--html", "-o", outDir, root)
			if code == 0 || out != "" || !strings.Contains(errOut, tc.want) {
				t.Fatalf("doc: exit %d, stdout %q, stderr %q; want %q", code, out, errOut, tc.want)
			}
			entries, err := os.ReadDir(outDir)
			data, readErr := os.ReadFile(marker)
			if err != nil || readErr != nil || len(entries) != 1 || string(data) != "previous publication" {
				t.Fatalf("failed doc changed publication: %v / %v, %q", err, readErr, data)
			}
		})
	}
}

func TestDocDoesNotRunSnippetsWithoutOptIn(t *testing.T) {
	std, root := docSnippetModule(t, "```kigumi run\nfor {}\n```\n")
	code, out, errOut := clitest.Execute(t, "--std", std, "doc", root)
	if code != 0 || !strings.Contains(out, "for {}") {
		t.Fatalf("doc: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestDocChecksScriptSnippets(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := t.TempDir()
	clitest.WriteFiles(t, root, map[string]string{
		"script.kg":    "/// ```kigumi run\n/// print \"42\"\n/// ```\n/// ```text stdout\n/// 42\n/// ```\npub fn answer() -> Int { 42 }\n",
		"unrelated.kg": "pub fn broken(\n",
	}, time.Now())
	code, _, errOut := clitest.Execute(t, "--std", std, "doc", "--check-snippets", filepath.Join(root, "script.kg"))
	if code != 0 || !strings.Contains(errOut, "checked 1 documentation snippets") {
		t.Fatalf("doc script: exit %d, stderr %q", code, errOut)
	}
}

func TestDocSnippetChecksRequireCompleteSource(t *testing.T) {
	std, root := docSnippetModule(t, "")
	code, out, errOut := clitest.Execute(t, "--std", std, "doc", "--check-snippets", "--allow-incomplete", root)
	if code == 0 || out != "" || !strings.Contains(errOut, "none of the others") {
		t.Fatalf("doc flags: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
