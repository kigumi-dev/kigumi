package workspace

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"kigumi/internal/cli/ops"
	"kigumi/internal/cli/session"
)

type releaseOptions struct {
	Plan      bool
	Candidate string
	Tags      []string
	Output    string
	JSON      bool
}

type options struct {
	command     string
	session     session.Session
	ctx         context.Context
	chdir       string
	json        bool
	members     []string
	check       ops.CheckOptions
	testFlags   ops.TestFlagValues
	formatWrite bool
	formatCheck bool
	get         ops.WorkspaceGetOptions
	release     releaseOptions
}

func parseOptions(cmd *cobra.Command, _ []string) (options, error) {
	f := cmd.Flags()
	chdir, _ := f.GetString("chdir")
	s := session.Read(cmd)
	opts := options{command: cmd.Name(), session: s, ctx: cmd.Context(), chdir: chdir}
	switch opts.command {
	case "list":
		opts.json, _ = f.GetBool("json")
	case "get":
		opts.get.Update, _ = f.GetBool("update")
		opts.get.Refresh, _ = f.GetBool("refresh-revisions")
		opts.get.Offline, _ = f.GetBool("offline")
		opts.get.DiffJSON, _ = f.GetBool("diff-json")
	case "verify":
	case "graph":
		opts.json, _ = f.GetBool("json")
	case "check":
		diag, err := session.ReadDiagOptions(cmd)
		if err != nil {
			return opts, err
		}
		opts.check = ops.CheckOptions{Session: s, Diag: diag}
		opts.members, _ = f.GetStringArray("member")
	case "test":
		opts.testFlags.List, _ = f.GetBool("list")
		opts.testFlags.Filter, _ = f.GetString("filter")
		opts.testFlags.PerTestTimeout, _ = f.GetDuration("timeout")
		opts.testFlags.SuiteTimeout, _ = f.GetDuration("suite-timeout")
		opts.testFlags.JSON, _ = f.GetBool("json")
		opts.testFlags.Native, _ = f.GetBool("native")
		opts.members, _ = f.GetStringArray("member")
	case "fmt":
		opts.formatWrite, _ = f.GetBool("write")
		opts.formatCheck, _ = f.GetBool("check")
		opts.members, _ = f.GetStringArray("member")
	case "release":
		opts.release.Plan, _ = f.GetBool("plan")
		opts.release.Candidate, _ = f.GetString("candidate")
		opts.release.Tags, _ = f.GetStringArray("tag")
		opts.release.Output, _ = f.GetString("output")
		opts.release.JSON, _ = f.GetBool("json")
		if !opts.release.Plan {
			return opts, fmt.Errorf("workspace release requires --plan; publication is not supported")
		}
	}
	return opts, nil
}
