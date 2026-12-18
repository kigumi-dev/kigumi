package driver

import (
	"fmt"
	"path/filepath"
	"strings"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/policy"
)

func readRootManifest(root string, opts LoadOptions) (module.ModFile, bool, error) {
	if opts.Validation != nil {
		if err := opts.Validation.verify(root, opts); err != nil {
			return module.ModFile{}, false, err
		}
	}
	if opts.Workspace == nil {
		return module.ReadModFile(root)
	}
	if opts.Policy.Dependency == policy.DependencyLocked {
		return module.ModFile{}, false, fmt.Errorf("release builds cannot use a development workspace; build the member independently")
	}
	member, err := opts.Workspace.MemberRoot(root)
	return member.Manifest, err == nil, err
}

func (m *Module) loadWorkspaceDeps(opts LoadOptions) error {
	return m.loadSelectedDeps(opts, opts.Workspace.Lock, true, opts.Workspace.Dependencies(m.Name))
}

func (m *Module) dependencyDir(r module.Require, source module.SelectedSource) (string, error) {
	if m.opts.Workspace != nil {
		if source.Directory == "" {
			return "", fmt.Errorf("workspace dependency %s has no selected source", r.Key())
		}
		return source.Directory, nil
	}
	dir, _, err := module.DepDir(m.compiler, m.local, r, true)
	return dir, err
}

func readDependencyManifest(dir string, opts LoadOptions, source module.SelectedSource) (module.ModFile, bool, error) {
	if opts.Workspace != nil && source.Kind == "member" {
		member, err := opts.Workspace.MemberRoot(dir)
		return member.Manifest, err == nil, err
	}
	return module.ReadModFile(dir)
}

func (m *Module) resolutionIdentity() string {
	if m.opts.Validation != nil {
		return "validation:" + m.opts.Validation.digest
	}
	if m.opts.Workspace != nil {
		return "workspace:" + m.opts.Workspace.Digest
	}
	return "module"
}

func indexCacheDirectory(opts LoadOptions) string {
	if opts.PackageCache != "" && opts.Validation != nil {
		return filepath.Join(opts.PackageCache, "validation", strings.TrimPrefix(opts.Validation.digest, "h1:"))
	}
	if opts.PackageCache == "" || opts.Workspace == nil {
		return opts.PackageCache
	}
	return filepath.Join(opts.PackageCache, "workspace", strings.TrimPrefix(opts.Workspace.Digest, "h1:"))
}

func (m *Module) selectedSource(key string) module.SelectedSource {
	if m.opts.Workspace != nil {
		return m.opts.Workspace.Selection.Sources[key]
	}
	return module.SelectedSource{}
}
