package workspace

import (
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

func (c *ResolutionContext) Select(o buildconfig.CompilerOptions, resolve module.VersionResolver) (*module.Selection, error) {
	roots := make([]module.SelectionRoot, 0, len(c.Members))
	for _, m := range c.Members {
		roots = append(roots, module.SelectionRoot{Manifest: m.Manifest, Directory: m.Directory})
	}
	return module.SelectRoots(o, roots, resolve)
}

func (c *ResolutionContext) Resolve(o buildconfig.CompilerOptions) (*module.Selection, error) {
	resolved, err := c.ResolveForBuild(o)
	if err != nil {
		return nil, err
	}
	return resolved.Selection, nil
}
