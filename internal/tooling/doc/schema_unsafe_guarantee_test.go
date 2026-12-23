package doc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
	"kigumi/internal/tooling/doc"
)

// TestSchemaShowsUnsafeGuarantee checks that a type's `@unsafeGuarantee` reaches
// the Markdown doc, and changes it.
func TestSchemaShowsUnsafeGuarantee(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "sock"), 0o755)
	write := func(guarantee string) *driver.Module {
		src := "/// Safety: fd is a plain OS handle.\n" + guarantee + "\npub type Socket = resource {\n    fd i32\n}\n"
		if err := os.WriteFile(filepath.Join(root, "sock", "sock.kg"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler()})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	m := write("@unsafeGuarantee(Send)")
	page := doc.Module(m, doc.Options{})["sock"]
	if !strings.Contains(page, "@unsafeGuarantee(Send)") {
		t.Errorf("doc output missing the guarantee:\n%s", page)
	}

	m = write("@unsafeGuarantee(Send, Sync)")
	page = doc.Module(m, doc.Options{})["sock"]
	if !strings.Contains(page, "@unsafeGuarantee(Send, Sync)") {
		t.Errorf("doc output missing the updated guarantee:\n%s", page)
	}
}
