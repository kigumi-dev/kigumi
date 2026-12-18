package workspace

import (
	"bytes"
	"context"
	"fmt"
	"os"

	"kigumi/internal/toolchain/module"
)

type Writer struct {
	workspace *ResolutionContext
	context   context.Context
	marker    string
	before    []byte
	existed   bool
	closed    bool
}

func (c *ResolutionContext) BeginWrite(ctx context.Context) (*Writer, error) {
	if c.overlay != nil {
		return nil, fmt.Errorf("workspace editor overlays are read-only; save the files and run `kigumi workspace get`")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	marker := c.LockPath + ".writing"
	if err := os.Mkdir(marker, 0o700); err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("workspace writer is already active at %s; retry after it finishes, or remove the marker after confirming the previous writer has stopped", marker)
		}
		return nil, err
	}
	w := &Writer{workspace: c, context: ctx, marker: marker}
	var err error
	w.before, err = os.ReadFile(c.LockPath)
	w.existed = err == nil
	if err != nil && !os.IsNotExist(err) {
		w.Close()
		return nil, err
	}
	if err := w.checkInputs(); err != nil {
		w.Close()
		return nil, err
	}
	return w, nil
}

func (w *Writer) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	return os.Remove(w.marker)
}

func (w *Writer) checkInputs() error {
	if err := w.context.Err(); err != nil {
		return err
	}
	fresh, err := Read(w.workspace.File, w.workspace.options)
	if err != nil {
		return err
	}
	if fresh.Inputs != w.workspace.Inputs {
		return fmt.Errorf("workspace inputs changed during get; run `kigumi workspace get` again")
	}
	return nil
}

func (w *Writer) Save(state module.LockState) error {
	if w.closed {
		return fmt.Errorf("workspace writer is closed")
	}
	if state.Kind != module.LockKindWorkspace || state.Inputs != w.workspace.Inputs {
		return fmt.Errorf("workspace lock does not describe the acquired inputs")
	}
	if err := w.checkInputs(); err != nil {
		return err
	}
	current, err := os.ReadFile(w.workspace.LockPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if (err == nil) != w.existed || !bytes.Equal(current, w.before) {
		return fmt.Errorf("workspace lock changed during get; run `kigumi workspace get` again")
	}
	return module.WriteLockStateFile(w.workspace.LockPath, state)
}
