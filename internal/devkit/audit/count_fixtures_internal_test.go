package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func writeAuditKG(t *testing.T, root, name, src string) {
	t.Helper()
	path := filepath.Join(root, "std", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCountTestBlocksIgnoresComments(t *testing.T) {
	src := `/*
test "block comment" {
}
*/
// test "line comment" {
test "real" {
}
`
	tree := syntax.Parse(token.NewFile("a.kg", []byte(src)))
	if len(tree.Diags) != 0 {
		t.Fatalf("test source does not parse: %+v", tree.Diags)
	}
	root := t.TempDir()
	writeAuditKG(t, root, "a.kg", src)
	got, err := countTestBlocks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("countTestBlocks = %d, want 1", got)
	}
}

func TestCountTestBlocksLongLine(t *testing.T) {
	src := "// " + strings.Repeat("x", 70*1024) + "\ntest \"long\" {\n}\n"
	root := t.TempDir()
	writeAuditKG(t, root, "long.kg", src)
	got, err := countTestBlocks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("countTestBlocks = %d, want 1", got)
	}
}
