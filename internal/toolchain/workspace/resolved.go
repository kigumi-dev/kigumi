package workspace

import (
	"fmt"
	"path/filepath"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

type Resolved struct {
	Context   *ResolutionContext
	Selection *module.Selection
	Lock      module.Lock
	Digest    string
}

func (c *ResolutionContext) ResolveForBuild(o buildconfig.CompilerOptions) (*Resolved, error) {
	state, err := c.ReadLock()
	if err != nil {
		return nil, err
	}
	lock := state.LockView()
	lock.Complete = true
	sel, err := c.Select(o, module.LockResolver(lock))
	if err != nil {
		return nil, fmt.Errorf("workspace resolution: %w; run `kigumi workspace get`", err)
	}
	if err := c.verifySelection(o, state, sel); err != nil {
		return nil, err
	}
	data, err := module.EncodeLock(state)
	if err != nil {
		return nil, err
	}
	return &Resolved{Context: c, Selection: sel, Lock: lock, Digest: module.LockBytesDigest(data)}, nil
}

func (c *ResolutionContext) MemberPath(path string) (Member, error) {
	for _, member := range c.Members {
		if path == member.Path {
			return member, nil
		}
	}
	return Member{}, fmt.Errorf("%q is not a declared Member.path; choose a member with `kigumi workspace list`", path)
}

// MemberManifest returns member's manifest with the workspace root Toolchain
// applied. Compatibility stays with the member's own constraint (each member
// was validated when loaded); exact selection pins prefer the workspace root,
// matching the documented root-priority rule. A member's exact source never
// applies while a workspace is selected, and a missing workspace Zig pin falls
// back to the member's own.
func (c *ResolutionContext) MemberManifest(member Member) module.ModFile {
	mf := member.Manifest
	mf.Toolchain = c.EffectiveToolchain(member.Manifest.Toolchain)
	return mf
}

// EffectiveToolchain merges the workspace root's exact pins into member.
func (c *ResolutionContext) EffectiveToolchain(member module.Toolchain) module.Toolchain {
	out := member
	out.Kigumi.Source = c.Toolchain.Kigumi.Source
	if c.Toolchain.Zig.Version != "" {
		out.Zig = c.Toolchain.Zig
	}
	return out
}

func (r *Resolved) MemberRoot(root string) (Member, error) {
	abs, err := r.Context.options.Compiler.Abs(root)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return Member{}, err
	}
	for _, member := range r.Context.Members {
		if abs == member.Directory {
			member.Manifest = r.Context.MemberManifest(member)
			return member, nil
		}
	}
	return Member{}, fmt.Errorf("%s is not a member root of %s; select a declared member", root, r.Context.File)
}

func (r *Resolved) Dependencies(name string) *module.Selection {
	sel := &module.Selection{Requires: map[string]module.Require{}, Sources: map[string]module.SelectedSource{}}
	for _, key := range r.Selection.Reachable[name] {
		sel.Requires[key] = r.Selection.Requires[key]
		sel.Sources[key] = r.Selection.Sources[key]
	}
	return sel
}
