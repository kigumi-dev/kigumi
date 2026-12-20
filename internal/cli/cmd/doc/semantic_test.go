package doc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kigumi/internal/cli/clitest"
)

func TestDocRejectsSemanticErrorsBeforePublishing(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := t.TempDir()
	clitest.WriteFiles(t, root, map[string]string{
		"mod.kg": "Module { name: \"example\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"lib.kg": "pub fn broken() -> Int { \"wrong\" }\n",
	}, time.Now())
	for _, mode := range []string{"stdout", "markdown", "html"} {
		t.Run(mode, func(t *testing.T) {
			outDir := t.TempDir()
			marker := filepath.Join(outDir, "index.html")
			if err := os.WriteFile(marker, []byte("previous publication"), 0o644); err != nil {
				t.Fatal(err)
			}
			args := []string{"--std", std, "doc"}
			if mode != "stdout" {
				args = append(args, "-o", outDir)
			}
			if mode == "html" {
				args = append(args, "--html")
			}
			code, out, errOut := clitest.Execute(t, append(args, root)...)
			if code != 1 || out != "" || !strings.Contains(errOut, "E400") {
				t.Fatalf("doc: exit %d, stdout %q, stderr %q", code, out, errOut)
			}
			entries, err := os.ReadDir(outDir)
			before, readErr := os.ReadFile(marker)
			if err != nil || readErr != nil || len(entries) != 1 || string(before) != "previous publication" {
				t.Fatalf("failed doc changed its destination: entries %v, marker %q, errors %v / %v", entries, before, err, readErr)
			}
		})
	}
}

func TestDocAllowIncompleteReportsSemanticErrors(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := t.TempDir()
	clitest.WriteFiles(t, root, map[string]string{
		"mod.kg": "Module { name: \"example\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"lib.kg": "pub fn broken() -> Int { \"wrong\" }\n",
	}, time.Now())
	code, out, errOut := clitest.Execute(t, "--std", std, "doc", "--allow-incomplete", root)
	if code != 0 || !strings.Contains(out, "pub fn broken() -> Int") || !strings.Contains(errOut, "E400") {
		t.Fatalf("doc: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestDocAllowIncompleteRejectsParseErrors(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := t.TempDir()
	clitest.WriteFiles(t, root, map[string]string{
		"mod.kg": "Module { name: \"example\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"lib.kg": "pub fn broken(\n",
	}, time.Now())
	code, out, errOut := clitest.Execute(t, "--std", std, "doc", "--allow-incomplete", root)
	if code != 1 || out != "" || !strings.Contains(errOut, "E2199") {
		t.Fatalf("doc: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestDocEntryChecksUnimportedPackages(t *testing.T) {
	std, _ := filepath.Abs("../../../../std")
	root := t.TempDir()
	clitest.WriteFiles(t, root, map[string]string{
		"mod.kg":          "Module { name: \"example\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"lib/lib.kg":      "pub fn broken() -> Int { \"wrong\" }\n",
		"cmd/app/main.kg": "print \"ok\"\n",
	}, time.Now())
	code, out, errOut := clitest.Execute(t, "--std", std, "doc", filepath.Join(root, "cmd/app/main.kg"))
	if code != 1 || out != "" || !strings.Contains(errOut, "E400") {
		t.Fatalf("doc: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
