package workspace

import (
	"bytes"
	"os"
	"path/filepath"

	"kigumi/internal/toolchain/module"
)

func cloneOverlay(overlay map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(overlay))
	for path, data := range overlay {
		path = filepath.Clean(path)
		data = bytes.Clone(data)
		out[path] = data
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			out[resolved] = data
		}
	}
	return out
}

func readFile(overlay map[string][]byte, path string) ([]byte, error) {
	if data, ok := overlay[path]; ok {
		return data, nil
	}
	return os.ReadFile(path)
}

func (c *ResolutionContext) readLockState() (module.LockState, error) {
	if data, ok := c.overlay[c.LockPath]; ok {
		return module.DecodeLock(c.LockPath, module.LockKindWorkspace, data)
	}
	return module.ReadLockStateFile(c.LockPath, module.LockKindWorkspace)
}
