package workspace

import (
	"path/filepath"

	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
)

func runFmt(io session.IO, opts options) error {
	context, err := readContext(opts)
	if err != nil {
		return err
	}
	members, err := selectMembers(context, opts.members)
	if err != nil {
		return err
	}
	roots := make([]string, 0, len(members))
	for _, member := range members {
		roots = append(roots, member.Directory)
	}
	formatOpts, err := ops.NewFormatOptions(roots, opts.formatWrite, opts.formatCheck)
	if err != nil {
		return err
	}
	formatOpts.ModuleRoots = true
	excluded := []string{context.File, context.LockPath}
	formatOpts.Excluded = make(map[string]bool, len(excluded))
	for _, path := range excluded {
		formatOpts.Excluded[filepath.Clean(path)] = true
		if real, err := filepath.EvalSymlinks(path); err == nil {
			formatOpts.Excluded[real] = true
		}
	}
	return ops.RunFormat(io, formatOpts)
}
