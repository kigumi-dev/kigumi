package doc

import (
	"fmt"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/driver"
)

func CheckSnippets(m *driver.Module, pages map[string]string) (int, error) {
	all, err := snippets(pages)
	if err != nil {
		return 0, err
	}
	for i, s := range all {
		if err := checkSnippet(m, s); err != nil {
			return i, s.errorf("%v", err)
		}
	}
	return len(all), nil
}

func checkSnippet(m *driver.Module, s snippet) error {
	n, err := m.DocSnippet(s.source)
	if err != nil {
		return fmt.Errorf("load snippet: %w", err)
	}
	if n.HasParseErrors() {
		return fmt.Errorf("snippet must parse before its semantic errors can be checked:\n%s", n.Diagnostics())
	}
	n.AttachSession(driver.NewCompilationSession())
	res, err := driver.Check(n)
	if err != nil {
		return err
	}
	if s.mode == "compile-fail" {
		found := map[string]bool{}
		for _, d := range res.DiagnosticsAll() {
			if d.Severity == diag.Error {
				if d.Code == "E102" {
					return fmt.Errorf("snippet dependency could not be loaded:\n%s", res.Render())
				}
				file := res.Source(d.Loc.Source)
				if file == nil || file.Name != n.Entry {
					return fmt.Errorf("error outside the snippet:\n%s", res.Render())
				}
				found[d.Code] = true
			}
		}
		if !sameErrorCodes(found, s.codes) {
			return fmt.Errorf("expected exactly errors %s; compiler reported:\n%s", strings.Join(s.codes, " "), res.Render())
		}
		return nil
	}
	if res.HasErrors() {
		return fmt.Errorf("snippet does not compile:\n%s", res.Render())
	}
	if s.mode == "run" {
		out, err := driver.RunDocSnippet(n)
		if err != nil {
			return err
		}
		if out != s.output {
			return fmt.Errorf("stdout mismatch: got %q, want %q", out, s.output)
		}
	}
	return nil
}

func sameErrorCodes(found map[string]bool, expected []string) bool {
	want := map[string]bool{}
	for _, code := range expected {
		want[code] = true
	}
	if len(found) != len(want) {
		return false
	}
	for code := range want {
		if !found[code] {
			return false
		}
	}
	return true
}
