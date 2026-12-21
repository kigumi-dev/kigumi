package driver

import (
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/workspace"
)

func (m *Module) validateWorkspaceFile(dir string) error {
	path := filepath.Join(dir, module.WorkspaceFileName)
	src, overlay := m.overlayAt(path)
	if !overlay {
		var err error
		src, err = os.ReadFile(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return validateWorkspaceSource(path, src)
}

func validateWorkspaceSource(path string, src []byte) error {
	if filepath.Base(path) != module.WorkspaceFileName {
		return nil
	}
	f := token.NewFile(path, src)
	_, ds := workspace.Parse(f)
	if d, ok := diag.FirstError(ds); ok {
		return fmt.Errorf("%s", diag.RenderAll(f, []diag.Diagnostic{d}))
	}
	return nil
}
