package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

type Member struct {
	Path          string         `json:"path"`
	Name          string         `json:"name"`
	Directory     string         `json:"directory"`
	Manifest      module.ModFile `json:"-"`
	manifestBytes []byte
}

func Members(root string, manifest Manifest, compiler buildconfig.CompilerOptions) ([]Member, []diag.Diagnostic) {
	return membersFrom(root, manifest, nil, compiler)
}

func membersFrom(root string, manifest Manifest, overlay map[string][]byte, compiler buildconfig.CompilerOptions) ([]Member, []diag.Diagnostic) {
	var members []Member
	var ds []diag.Diagnostic
	absolute, err := compiler.Abs(root)
	if err == nil {
		root, err = filepath.EvalSymlinks(absolute)
	}
	if err != nil {
		return nil, []diag.Diagnostic{workspaceDiag(token.Span{}, err.Error(), "open an existing workspace directory")}
	}
	var identities []os.FileInfo
	names := map[string]string{}
	for _, spec := range manifest.Members {
		member, identity, err := readMember(root, spec.Path, overlay)
		if err == nil {
			if prior, ok := names[member.Name]; ok {
				err = fmt.Errorf("members %q and %q have the same module name %q", prior, spec.Path, member.Name)
			}
		}
		if err == nil {
			for i, prior := range identities {
				if os.SameFile(prior, identity) {
					err = fmt.Errorf("members %q and %q name the same physical directory", members[i].Path, spec.Path)
					break
				}
			}
		}
		if err != nil {
			ds = append(ds, workspaceDiag(spec.Span, err.Error(), "select distinct module directories inside the workspace; each needs its own mod.kg and Module name"))
			continue
		}
		names[member.Name] = spec.Path
		members = append(members, member)
		identities = append(identities, identity)
	}
	return members, ds
}

func readMember(root, memberPath string, overlay map[string][]byte) (Member, os.FileInfo, error) {
	dir, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(memberPath)))
	if err != nil {
		return Member{}, nil, fmt.Errorf("member %q: %w", memberPath, err)
	}
	if !withinRoot(root, dir) {
		return Member{}, nil, fmt.Errorf("member %q resolves outside the workspace", memberPath)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return Member{}, nil, err
	}
	if !info.IsDir() {
		return Member{}, nil, fmt.Errorf("member %q is not a directory", memberPath)
	}
	file, err := filepath.EvalSymlinks(filepath.Join(dir, module.ManifestName))
	if err != nil {
		return Member{}, nil, fmt.Errorf("member %q needs mod.kg: %w", memberPath, err)
	}
	if !withinRoot(root, file) {
		return Member{}, nil, fmt.Errorf("member %q has a mod.kg outside the workspace", memberPath)
	}
	src, err := readFile(overlay, file)
	if err != nil {
		return Member{}, nil, err
	}
	f := token.NewFile(file, src)
	mf, ds := module.ParseModFile(f)
	if d, ok := diag.FirstError(ds); ok {
		return Member{}, nil, fmt.Errorf("member %q: %s", memberPath, diag.RenderAll(f, []diag.Diagnostic{d}))
	}
	if mf.Name == "" {
		return Member{}, nil, fmt.Errorf("member %q needs a non-empty Module name in mod.kg", memberPath)
	}
	return Member{Path: memberPath, Name: mf.Name, Directory: dir, Manifest: mf, manifestBytes: src}, info, nil
}

func withinRoot(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
