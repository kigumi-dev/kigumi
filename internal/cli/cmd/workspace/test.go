package workspace

import (
	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
)

func runTest(io session.IO, opts options) error {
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
	target := ""
	if len(members) > 0 {
		target = members[0].Directory
	}
	testOpts, err := ops.NewTestOptions(opts.session, target, opts.testFlags)
	if err != nil {
		return err
	}
	return ops.TestWorkspace(io, testOpts, resolved, members)
}
