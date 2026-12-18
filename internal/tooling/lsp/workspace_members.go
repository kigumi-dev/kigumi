package lsp

import (
	"os"
	"path/filepath"

	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/workspace"
)

func (w *editorWorkspace) declaredMembers(overlay map[string][]byte) map[string]bool {
	data, ok := overlay[w.file]
	if !ok {
		var err error
		data, err = os.ReadFile(w.file)
		if err != nil {
			return nil
		}
	}
	manifest, _ := workspace.Parse(token.NewFile(w.file, data))
	roots := map[string]bool{}
	for _, member := range manifest.Members {
		path := filepath.Join(filepath.Dir(w.file), filepath.FromSlash(member.Path))
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		roots[path] = true
	}
	return roots
}
