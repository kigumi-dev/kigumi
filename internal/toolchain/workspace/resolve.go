package workspace

import (
	"fmt"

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
	state, err := c.ReadLock()
	if err != nil {
		return nil, err
	}
	lock := state.LockView()
	lock.Complete = true
	selection, err := c.Select(o, module.LockResolver(lock))
	if err != nil {
		return nil, fmt.Errorf("workspace resolution: %w; run `kigumi workspace get`", err)
	}
	if err := c.verifySelection(o, state, selection); err != nil {
		return nil, err
	}
	return selection, nil
}
