package workspace

import (
	"fmt"
	"slices"
	"strings"

	"kigumi/internal/toolchain/module"
)

func (c *ResolutionContext) inputsDigest() string {
	members := slices.Clone(c.Members)
	slices.SortFunc(members, func(a, b Member) int { return strings.Compare(a.Path, b.Path) })
	data := [][]byte{[]byte("workspace-v1"), c.manifestBytes}
	for _, m := range members {
		data = append(data, []byte(m.Path), []byte(m.Name), m.manifestBytes)
	}
	return module.LockInputsDigest(module.LockResolverOrderedV1, data, nil)
}

func (c *ResolutionContext) ReadLock() (module.LockState, error) {
	state, err := module.ReadLockStateFile(c.LockPath, module.LockKindWorkspace)
	if err != nil {
		return module.LockState{}, fmt.Errorf("%s: %w; run `kigumi workspace get`", c.LockPath, err)
	}
	if state.Inputs != c.Inputs {
		return module.LockState{}, fmt.Errorf("%s is stale: workspace manifests changed; run `kigumi workspace get`", c.LockPath)
	}
	for _, binding := range state.Locks {
		if binding.SourceID == "" || binding.ResolutionID == "" {
			return module.LockState{}, fmt.Errorf("workspace dependency %s lacks revision evidence; run `kigumi workspace get`", binding.Key())
		}
	}
	return state, nil
}
