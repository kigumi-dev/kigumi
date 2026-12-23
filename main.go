package main

import (
	"embed"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/cli"
	clicolor "kigumi/internal/cli/color"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/manager"
)

// The std stubs ship inside the executable so an installed kigumi works
// outside the repository.
//
//go:embed all:std
var stdFS embed.FS

func main() { os.Exit(run()) }

func run() (code int) {
	mode, pretty, debug := clicolor.Flags(os.Args[1:])
	if enabled, err := clicolor.Enabled(mode, os.Stderr); err == nil {
		diag.UseColor(enabled)
	}
	_ = diag.UsePrettyMode(pretty)
	sem.ConfigureStdUnit(session.StdUnit())
	driver.SetStdUnitDefault(false)
	opts := session.CompilerOptions()
	diag.UsePathRoots(opts.Cwd, opts.Home)
	defer func() {
		if r := recover(); r != nil {
			exit.PrintInternal(os.Stderr, r, debug)
			code = exit.Internal
		}
	}()
	if reexec, childCode, err := manager.MaybeReexec(os.Args, session.ManagerOptions(), os.Stderr); reexec {
		if err != nil {
			exit.PrintError(os.Stderr, err, debug)
			return 1
		}
		return childCode
	} else if err != nil {
		exit.PrintError(os.Stderr, err, debug)
		return 1
	}
	session.SetEmbeddedStd(stdFS, "std")
	dispatchShell()
	root := cli.New()
	return exit.Execute(root, cli.Debug(root))
}

// dispatchShell makes the same binary usable as a login shell. A kgsh
// symlink with no arguments enters the REPL; a .kg argument keeps the normal
// script runner, and flags are REPL flags.
func dispatchShell() {
	base := filepath.Base(os.Args[0])
	if base != "kgsh" && base != "-kgsh" {
		return
	}
	args := os.Args[1:]
	if len(args) > 0 && strings.HasSuffix(args[0], ".kg") {
		return
	}
	os.Args = append([]string{os.Args[0], "repl"}, args...)
}
