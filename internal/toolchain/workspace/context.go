package workspace

import (
	"fmt"
	"path/filepath"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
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
	// Toolchain is the workspace root's Toolchain record; member builds inherit
	// its exact pins (see MemberManifest) without changing workspace JSON.
	Toolchain     module.Toolchain `json:"-"`
	options       Options
	manifestBytes []byte
	overlay       map[string][]byte
}

type Options struct {
	NoLocal  bool
	Compiler buildconfig.CompilerOptions
}

func Read(file string, opts Options) (*ResolutionContext, error) {
	return read(file, opts, nil)
}

func ReadOverlay(file string, opts Options, overlay map[string][]byte) (*ResolutionContext, error) {
	return read(file, opts, cloneOverlay(overlay))
}

func read(file string, opts Options, overlay map[string][]byte) (*ResolutionContext, error) {
	file, err := opts.Compiler.Abs(file)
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
	src, err := readFile(overlay, resolved)
	if err != nil {
		return nil, err
	}
	f := token.NewFile(file, src)
	manifest, ds := Parse(f)
	if d, ok := diag.FirstError(ds); ok {
		return nil, fmt.Errorf("%s", diag.RenderAll(f, []diag.Diagnostic{d}))
	}
	members, ds := membersFrom(root, manifest, overlay, opts.Compiler)
	if d, ok := diag.FirstError(ds); ok {
		return nil, fmt.Errorf("%s", diag.RenderAll(f, []diag.Diagnostic{d}))
	}
	ctx := &ResolutionContext{FormatVersion: 1, Mode: "workspace", File: file, Root: root, LockPath: filepath.Join(root, LockName), Members: members, Toolchain: manifest.Toolchain, options: opts, manifestBytes: src, overlay: overlay}
	if err := ctx.checkLocalSettings(opts); err != nil {
		return nil, err
	}
	ctx.Inputs = ctx.inputsDigest()
	return ctx, nil
}
