package workspace

import (
	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
)

func runGet(io session.IO, opts options) error {
	context, err := readContext(opts)
	if err != nil {
		return err
	}
	return ops.WorkspaceGet(opts.ctx, io, context, opts.get)
}
