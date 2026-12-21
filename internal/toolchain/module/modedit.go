package module

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/base/fsx"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/version"
)

// WriteManifest creates root/mod.kg naming the module and the toolchain
// it is written for; it refuses to overwrite one.
func WriteManifest(root, name string) error {
	if err := ValidModuleName(name); err != nil {
		return err
	}
	path := filepath.Join(root, ManifestName)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	var sb strings.Builder
	writeRecord(&sb, "Module", "name", name)
	sb.WriteString("\n")
	writeToolchainRecord(&sb, ">="+version.Toolchain, version.Zig)
	return fsx.WriteFileAtomic(path, []byte(sb.String()), 0o644)
}

// writeToolchainRecord emits the canonical manifest Toolchain record.
func writeToolchainRecord(sb *strings.Builder, kigumiVersion, zigVersion string) {
	fmt.Fprintf(sb, "Toolchain {\n    kigumi: Kigumi {\n        version: %s\n    }\n", kigumiQuote(kigumiVersion))
	if zigVersion != "" {
		fmt.Fprintf(sb, "    zig: Zig {\n        version: %s\n    }\n", kigumiQuote(zigVersion))
	}
	sb.WriteString("}\n")
}

// AppendRequire adds a Require to the end of root/mod.kg; the next content is validated with the normal manifest reader before being written.
func AppendRequire(root string, r Require) error {
	mf, ok, err := ReadModFile(root)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s has no %s; run `kigumi mod init`", root, ManifestName)
	}
	if err := alreadyRequired(mf, r); err != nil {
		return err
	}
	path := filepath.Join(root, ManifestName)
	var sb strings.Builder
	sb.WriteString("\n")
	writeRecord(&sb, "Require", "name", r.Name, "version", r.Version, "alias", r.Alias, "url", r.URL)
	next, err := nextFileContent(path, sb.String())
	if err != nil {
		return err
	}
	nf := token.NewFile(ManifestName, next)
	_, ds := ParseModFile(nf)
	if d, ok := diag.FirstError(ds); ok {
		return fmt.Errorf("%s would become invalid: %s", path, diag.RenderAll(nf, []diag.Diagnostic{d}))
	}
	return fsx.WriteFileAtomic(path, next, 0o644)
}

// AppendScriptRequire adds a Require after a script's leading records, or after its shebang/comments and Kigumi record if it has none yet.
func AppendScriptRequire(path string, r Require) error {
	mf, _, err := ReadScriptManifest(path)
	if err != nil {
		return err
	}
	if err := alreadyRequired(mf, r); err != nil {
		return err
	}
	if err := ValidModuleName(r.Name); err != nil {
		return err
	}
	if err := ValidateVersionRequest(r.Version); err != nil {
		return err
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	t := syntax.Parse(token.NewFile(filepath.Base(path), src))
	var sb strings.Builder
	if mf.KigumiVersion() == "" {
		writeToolchainRecord(&sb, ">="+version.Toolchain, "")
	}
	writeRecord(&sb, "Require", "name", r.Name, "version", r.Version, "alias", r.Alias, "url", r.URL)
	at := len(src)
	if stmts := t.List(t.Root); stmts.Len() > 0 {
		if n := leadingRecords(t); n > 0 {
			recs, _ := recordsWithSpec(t, stmts, n, scriptSpecs())
			at = scriptRecordInsertAt(src, int(recs[n-1].Span.End))
		} else {
			at = lineStart(src, int(stmts.At(0).Span().Start))
			sb.WriteString("\n")
		}
	}
	insert := sb.String()
	if at > 0 && src[at-1] != '\n' {
		insert = "\n" + insert
	}
	out := append(append(append([]byte{}, src[:at]...), insert...), src[at:]...)
	parsed, has, err := parseScriptManifest(path, out)
	if err != nil {
		return fmt.Errorf("%s would become invalid: %w", path, err)
	}
	found := false
	for _, have := range parsed.Requires {
		if have.Key() == r.Key() {
			found = true
			break
		}
	}
	if !has || !found {
		return fmt.Errorf("%s would not record the added Require %s", path, r.Key())
	}
	return fsx.WriteFileAtomic(path, out, 0o644)
}

// scriptRecordInsertAt picks the end of the line holding the last leading
// record, unless executable code follows it on that line; then the record ends
// after the separating semicolon.
func scriptRecordInsertAt(src []byte, recEnd int) int {
	i := recEnd
	for i < len(src) && (src[i] == ' ' || src[i] == '\t') {
		i++
	}
	semi := i < len(src) && src[i] == ';'
	if semi {
		i++
		for i < len(src) && (src[i] == ' ' || src[i] == '\t') {
			i++
		}
	}
	if i == len(src) || src[i] == '\n' || src[i] == '\r' || strings.HasPrefix(string(src[i:]), "//") {
		return lineEnd(src, recEnd)
	}
	if semi {
		return i
	}
	return recEnd
}

// lineEnd is the offset just past the line containing pos, so the closing
// brace of a record is skipped.
func lineEnd(src []byte, pos int) int {
	for pos < len(src) && src[pos-1] != '\n' {
		pos++
	}
	return pos
}

func lineStart(src []byte, pos int) int {
	for pos > 0 && src[pos-1] != '\n' {
		pos--
	}
	return pos
}

func alreadyRequired(mf ModFile, r Require) error {
	for _, have := range mf.Requires {
		if have.Key() == r.Key() {
			return fmt.Errorf("%s is already required at %s", r.Key(), have.Version)
		}
	}
	return nil
}

// RemoveRequires deletes the named dependencies' Require records from root/mod.kg line by line, with the comment lines directly above each, and leaving other records untouched.
func RemoveRequires(root string, names map[string]bool) error {
	path := filepath.Join(root, ManifestName)
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	f := token.NewFile(ManifestName, src)
	recs, ds := ParseRecordsWithSpec(f, manifestSpecs())
	if len(ds) > 0 {
		return fmt.Errorf("%s has errors; fix them first", path)
	}
	next, changed := dropRecords(f, recs, true, func(r Record) bool {
		if r.Kind != "Require" {
			return false
		}
		key := r.Fields["alias"]
		if key == "" {
			key = r.Fields["name"]
		}
		return names[key]
	})
	if !changed {
		return nil
	}
	out := token.NewFile(ManifestName, next)
	_, ds = ParseModFile(out)
	if d, ok := diag.FirstError(ds); ok {
		return fmt.Errorf("%s would become invalid: %s", path, diag.RenderAll(out, []diag.Diagnostic{d}))
	}
	return fsx.WriteFileAtomic(path, next, 0o644)
}

// writeRecord prints a record in the formatter's canonical layout; empty
// values are left out.
func writeRecord(sb *strings.Builder, kind string, kv ...string) {
	var fields []string
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			fields = append(fields, kv[i]+": "+kigumiQuote(kv[i+1]))
		}
	}
	if len(fields) == 1 {
		fmt.Fprintf(sb, "%s { %s }\n", kind, fields[0])
		return
	}
	fmt.Fprintf(sb, "%s {\n", kind)
	for _, f := range fields {
		fmt.Fprintf(sb, "    %s\n", f)
	}
	sb.WriteString("}\n")
}

// kigumiQuote renders s as a Kigumi string literal. Go's %q emits \xNN
// escapes, which Kigumi reads literally, leaves ${...} to interpolate and
// writes `\uXXXX` where only `\u{...}` is a valid escape, so a record must
// never be written with it: the next reader would reject the file.
func kigumiQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"', '$':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u{%x}`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
