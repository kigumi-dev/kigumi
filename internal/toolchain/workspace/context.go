package workspace

import (
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

type ResolutionContext struct {
	FormatVersion int      `json:"formatVersion"`
	Mode          string   `json:"mode"`
	File          string   `json:"workspaceFile,omitempty"`
	Root          string   `json:"root"`
	Member        string   `json:"member,omitempty"`
	LockPath      string   `json:"lockPath"`
	Members       []Member `json:"members"`
	Inputs        string   `json:"inputs"`
	options       Options
	manifestBytes []byte
}

type Options struct{ NoLocal bool }

func Read(file string, opts Options) (*ResolutionContext, error) {
	file, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(file))
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(file)
	if err != nil {
		return nil, err
	}
	if !withinRoot(root, resolved) {
		return nil, fmt.Errorf("workspace file %s resolves outside its directory", file)
	}
	src, err := os.ReadFile(resolved)
	if err != nil {
		return nil, err
	}
	f := token.NewFile(file, src)
	manifest, ds := Parse(f)
	if len(ds) != 0 {
		return nil, fmt.Errorf("%s", diag.RenderAll(f, ds))
	}
	members, ds := Members(root, manifest)
	if len(ds) != 0 {
		return nil, fmt.Errorf("%s", diag.RenderAll(f, ds))
	}
	ctx := &ResolutionContext{FormatVersion: 1, Mode: "workspace", File: file, Root: root, LockPath: filepath.Join(root, LockName), Members: members, options: opts, manifestBytes: src}
	if err := ctx.checkLocalSettings(opts); err != nil {
		return nil, err
	}
	ctx.Inputs = ctx.inputsDigest()
	return ctx, nil
}
