package module

import (
	"path"
	"strings"

	"kigumi/internal/lang/diag"
)

func nativePackageDiags(r Record) []diag.Diagnostic {
	name, present := r.Fields["package"]
	if !present {
		return nil
	}
	if name == "." {
		return nil
	}
	if name != "" && path.Clean(name) == name && !strings.HasPrefix(name, "/") && !strings.ContainsAny(name, `\:`) {
		valid := true
		for _, part := range strings.Split(name, "/") {
			valid = valid && part != ".." && part != "." && part != ""
		}
		if valid {
			return nil
		}
	}
	return []diag.Diagnostic{diag.Errorf(diag.Location{Span: r.Span}, r.Kind+" package must be a package directory relative to the module").WithHelp(`write package: "." for the root package or package: "backend/gtk" for a subpackage; omit package for module-wide inputs`)}
}
