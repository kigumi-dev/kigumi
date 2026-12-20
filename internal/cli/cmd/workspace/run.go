package workspace

import (
	"path/filepath"

	"kigumi/internal/cli/session"
	workspaceconfig "kigumi/internal/toolchain/workspace"
)

func run(io session.IO, opts options) error {
	switch opts.command {
	case "list":
		return runList(io, opts)
	case "get":
		return runGet(io, opts)
	case "verify":
		return runVerify(io, opts)
	case "graph":
		return runGraph(io, opts)
	case "check":
		return runCheck(io, opts)
	case "test":
		return runTest(io, opts)
	case "fmt":
		return runFmt(io, opts)
	case "release":
		return runRelease(io, opts)
	}
	return nil
}

func readContext(opts options) (*workspaceconfig.ResolutionContext, error) {
	file := opts.session.WorkspaceFile
	if file == "" {
		file = workspaceconfig.FileName
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(opts.chdir, file)
	}
	return opts.session.WorkspaceContext(file)
}

func selectMembers(ctx *workspaceconfig.ResolutionContext, paths []string) ([]workspaceconfig.Member, error) {
	if len(paths) == 0 {
		return ctx.Members, nil
	}
	members := make([]workspaceconfig.Member, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		member, err := ctx.MemberPath(path)
		if err != nil {
			return nil, err
		}
		if !seen[path] {
			members = append(members, member)
			seen[path] = true
		}
	}
	return members, nil
}
