package module

import (
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

var scriptFields = map[string][]string{
	"Require": {"name", "version", "url", "alias"},
	"Link":    {"library", "search", "framework", "frameworkSearch", "rpath", "when"},
	"Native":  {"when", "sysroot"},
}

func scriptSpecs() map[string]RecordSpec {
	specs := specsFromStrings(scriptFields, manifestLists)
	specs["Toolchain"] = ToolchainRecordSpec()
	return specs
}

// ScriptManifest decodes the leading manifest records of a parsed script; n is how many top-level statements they take.
// Parse diagnostics stay on t for the loader to report.
func ScriptManifest(t *syntax.Tree) (mf ModFile, n int, ds []diag.Diagnostic) {
	n = leadingRecords(t)
	if n == 0 {
		return ModFile{}, 0, nil
	}
	recs, ds := recordsWithSpec(t, t.List(t.Root), n, scriptSpecs())
	mf, more := modFileOf(recs, false)
	return mf, n, append(ds, more...)
}

// leadingRecords counts the manifest records at the top of a file.
func leadingRecords(t *syntax.Tree) int {
	specs := scriptSpecs()
	n := 0
	for st := range t.List(t.Root).Views() {
		if st.Kind() != syntax.ExprStmt {
			break
		}
		lit := st.AsExprStmt().Expr()
		if lit.Kind() != syntax.RecordLit {
			break
		}
		head := lit.AsRecordLit().Head()
		if head.Kind() != syntax.Ident {
			break
		}
		if _, ok := specs[head.Tok().Text()]; !ok {
			break
		}
		n++
	}
	return n
}

// ReadScriptManifest reads the leading records of a script file on disk;
// ok is false when it carries none.
func ReadScriptManifest(path string) (ModFile, bool, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return ModFile{}, false, err
	}
	return parseScriptManifest(path, src)
}

// parseScriptManifest is ReadScriptManifest's decoding, split out so a
// writer can re-parse a prospective next version before committing it.
func parseScriptManifest(path string, src []byte) (ModFile, bool, error) {
	t := syntax.Parse(token.NewFile(filepath.Base(path), src))
	mf, n, ds := ScriptManifest(t)
	for _, d := range t.Diags {
		if d.Severity == diag.Error {
			return mf, n > 0, fmt.Errorf("%s: %s", path, diag.RenderAll(t.File, []diag.Diagnostic{d}))
		}
	}
	if d, ok := diag.FirstError(ds); ok {
		return mf, n > 0, fmt.Errorf("%s: %s", path, diag.RenderAll(t.File, []diag.Diagnostic{d}))
	}
	if n == 0 {
		return ModFile{}, false, nil
	}
	return mf, true, nil
}
