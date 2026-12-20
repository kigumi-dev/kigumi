package workspace

import (
	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
)

func runCheck(io session.IO, opts options) error {
	context, err := readContext(opts)
	if err != nil {
		return err
	}
	members, err := selectMembers(context, opts.members)
	if err != nil {
		return err
	}
	resolved, err := context.ResolveForBuild(session.CompilerOptions())
	if err != nil {
		return err
	}
	return ops.CheckWorkspace(io, opts.check, resolved, members)
}
