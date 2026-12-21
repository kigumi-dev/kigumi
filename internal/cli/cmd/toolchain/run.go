package toolchain

import (
	"fmt"

	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/manager"
	"kigumi/internal/toolchain/version"
)

func managerOptions(opts options) manager.Options {
	mo := session.ManagerOptions()
	mo.Cwd = opts.cwd
	mo.WorkspaceFile = opts.workspace
	return mo
}

func runList(io session.IO, opts options) error {
	cur := version.Current()
	fmt.Fprintf(io.Out, "current: kigumi %s (%s)\n", cur.Release, cur.Commit)
	items, err := manager.InstalledToolchains(managerOptions(opts))
	if err != nil {
		return err
	}
	if len(items) == 0 {
		fmt.Fprintln(io.Out, "no installed toolchains")
		return nil
	}
	for _, it := range items {
		marker := " "
		if it.Selected {
			marker = ">"
		}
		if it.Current {
			marker = "*"
		}
		label := it.Release
		if it.Tag != "" {
			label += " (" + it.Tag + ")"
		}
		fmt.Fprintf(io.Out, "%s %s\t%s\t%s\n", marker, label, it.Commit, it.Binary)
	}
	return nil
}

func runUpdate(io session.IO, opts options) error {
	choice, err := manager.Update(opts.selector, opts.offline, managerOptions(opts))
	if err != nil {
		return err
	}
	if choice.Auto {
		fmt.Fprintln(io.Out, "using automatic toolchain selection")
		return nil
	}
	fmt.Fprintf(io.Out, "selected kigumi %s\n", choice.Label())
	return nil
}

func runSwitch(io session.IO, opts options) error {
	choice, err := manager.Switch(opts.selector, opts.offline, managerOptions(opts))
	if err != nil {
		return err
	}
	switch {
	case choice.Auto:
		fmt.Fprintln(io.Out, "using automatic toolchain selection")
	case choice.Local:
		fmt.Fprintf(io.Out, "using kigumi %s\n", choice.Label())
	default:
		fmt.Fprintf(io.Out, "switched to kigumi %s\n", choice.Label())
	}
	return nil
}
