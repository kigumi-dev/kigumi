package driver

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

type ValidationDependencies struct {
	root, manifest, digest string
	lock                   module.Lock
}

func ReadValidationDependencies(root, lockPath string, compiler buildconfig.CompilerOptions) (*ValidationDependencies, error) {
	root, err := compiler.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	lockPath, err = compiler.Abs(lockPath)
	if err != nil {
		return nil, err
	}
	lockPath, err = filepath.EvalSymlinks(lockPath)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, lockPath)
	if err != nil {
		return nil, err
	}
	if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
		return nil, fmt.Errorf("validation lock must be outside the candidate module")
	}
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return nil, err
	}
	state, err := module.DecodeLock(lockPath, module.LockKindModule, data)
	if err != nil {
		return nil, err
	}
	manifest, err := os.ReadFile(filepath.Join(root, module.ManifestName))
	if err != nil {
		return nil, err
	}
	if state.Inputs != module.LockInputsDigest(module.LockResolverOrderedV1, [][]byte{manifest}, nil) {
		return nil, fmt.Errorf("validation lock does not match the candidate manifest")
	}
	lock := state.LockView()
	lock.Complete = true
	return &ValidationDependencies{root: root, manifest: module.LockBytesDigest(manifest), digest: module.LockBytesDigest(data), lock: lock}, nil
}

func (v *ValidationDependencies) verify(root string, opts LoadOptions) error {
	if opts.Workspace != nil || opts.NoDeps {
		return fmt.Errorf("release validation dependencies cannot be combined with workspace or disabled dependency resolution")
	}
	actual, err := opts.Compiler.Abs(root)
	if err != nil {
		return err
	}
	actual, err = filepath.EvalSymlinks(actual)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(actual, module.ManifestName))
	if err != nil {
		return err
	}
	if actual != v.root || module.LockBytesDigest(data) != v.manifest {
		return fmt.Errorf("validation lock belongs to a different candidate manifest; regenerate the release plan")
	}
	return nil
}
