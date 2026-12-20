package workspace

import (
	"fmt"
	"path"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/version"
)

const FileName = module.WorkspaceFileName
const LockName = "workspace.lock.kg"

type MemberPath struct {
	Path string
	Span token.Span
}

type Manifest struct {
	Format    int
	Members   []MemberPath
	Toolchain module.Toolchain
}

func Parse(f *token.File) (Manifest, []diag.Diagnostic) {
	records, ds := module.ParseRecordsWithSpec(f, map[string]module.RecordSpec{
		"Workspace": {Fields: []string{"format"}},
		"Member":    {Fields: []string{"path"}},
		"Toolchain": module.ToolchainRecordSpec(),
	})
	for i := range ds {
		if len(ds[i].Help) == 0 {
			ds[i] = ds[i].WithHelp("write Workspace { format: \"1\" }, Member { path: \"lib\" } and Toolchain { kigumi: Kigumi { version: \">=0.1\" } } records; rename ordinary source files named workspace.kg")
		}
	}
	var m Manifest
	seenHeader := false
	seenToolchain := false
	seenPaths := map[string]bool{}
	for _, r := range records {
		switch r.Kind {
		case "Workspace":
			if seenHeader {
				ds = append(ds, workspaceDiag(r.Span, "workspace.kg needs exactly one Workspace record", "keep one Workspace { format: \"1\" } record"))
			}
			seenHeader = true
			if r.Fields["format"] != "1" {
				ds = append(ds, workspaceDiag(r.Span, fmt.Sprintf("unsupported workspace format %q", r.Fields["format"]), "use Workspace { format: \"1\" } with this compiler"))
			} else {
				m.Format = 1
			}
		case "Toolchain":
			if seenToolchain {
				ds = append(ds, workspaceDiag(r.Span, "workspace.kg needs at most one Toolchain record", `keep one Toolchain { kigumi: Kigumi { version: ">=0.1" } } record`))
				continue
			}
			seenToolchain = true
			tc, tds := module.ToolchainFromRecord(r)
			m.Toolchain = tc
			ds = append(ds, tds...)
			ds = append(ds, module.ToolchainCompatibilityDiags(tc, version.Release)...)
		case "Member":
			name, err := NormalizeMemberPath(r.Fields["path"])
			if err != nil {
				ds = append(ds, workspaceDiag(r.Span, err.Error(), "write Member { path: \"lib\" } for a directory inside the workspace"))
				continue
			}
			if seenPaths[name] {
				ds = append(ds, workspaceDiag(r.Span, fmt.Sprintf("duplicate workspace member path %q", name), "list each member directory once"))
				continue
			}
			seenPaths[name] = true
			m.Members = append(m.Members, MemberPath{Path: name, Span: r.Span})
		}
	}
	if !seenHeader {
		ds = append(ds, workspaceDiag(token.Span{}, "workspace.kg needs a Workspace record", "add Workspace { format: \"1\" }; rename ordinary source files named workspace.kg"))
	}
	if !seenToolchain {
		ds = append(ds, workspaceDiag(token.Span{}, "workspace.kg needs a Toolchain record", `add Toolchain { kigumi: Kigumi { version: ">=0.1" } }`))
	}
	if len(m.Members) == 0 {
		ds = append(ds, workspaceDiag(token.Span{}, "workspace needs at least one member", "add Member { path: \"lib\" } naming a module directory"))
	}
	return m, ds
}

func NormalizeMemberPath(name string) (string, error) {
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, `\:*?[]`) {
		return "", fmt.Errorf("member path %q must be a relative directory without glob characters", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("member path %q must not contain '..'", name)
		}
	}
	return path.Clean(name), nil
}

func workspaceDiag(span token.Span, message, help string) diag.Diagnostic {
	return diag.Errorf(diag.Location{Span: span}, message).WithHelp(help)
}
