package driver

import (
	"errors"
	"fmt"
	"io"
	"kigumi/internal/backend/vm"
)

// ErrNoEntry marks a module with no entry file, so the CLI can name the missing file.
var ErrNoEntry = vm.ErrNoEntry

// RunOptions is what the CLI resolved for one run.
type RunOptions struct {
	// Stdin replaces the process stdin when not nil.
	Stdin io.Reader
	// NoAccel runs std bodies in Kigumi instead of the Go accelerators.
	NoAccel bool
	// SecretSan enables the VM's constant-time shadow checker.
	SecretSan bool
	// FaultInjectAt is a test-only hook; see vm.Options.FaultInjectAt.
	FaultInjectAt int64
	// Cwd is the directory relative paths resolve against; empty means the process directory.
	Cwd string
}

// Run type-checks a loaded module and runs its entry file on the VM.
func Run(m *Module, stdout, stderr io.Writer, args []string) (int, error) {
	return RunWith(m, RunOptions{}, stdout, stderr, args)
}

// RunInput is Run with stdin replaced when stdin is not nil.
func RunInput(m *Module, stdin io.Reader, stdout, stderr io.Writer, args []string) (int, error) {
	return RunWith(m, RunOptions{Stdin: stdin}, stdout, stderr, args)
}

// RunWith type-checks m and runs its entry on the VM, failing before any
// output if the VM refuses the program.
func RunWith(m *Module, opts RunOptions, stdout, stderr io.Writer, args []string) (int, error) {
	a, err := Analyze(m)
	if err != nil {
		return 1, err
	}
	a.Snapshot()
	if a.Res.HasErrors() {
		io.WriteString(stderr, a.Res.Render())
		return 1, nil
	}
	supports := vm.SupportsRun
	if opts.SecretSan {
		supports = vm.Supports
	}
	if ok, why := supports(a.Prog); !ok {
		return 1, secretSanRefusal(vmRefusalError(why), opts.SecretSan)
	}
	return runVM(m, a, opts, stdout, stderr, args)
}

// secretSanRefusal keeps `kigumi build` from standing in for a shadow check: only the VM carries the
// secret labels, so a program the VM refuses cannot be checked at all. Without the flag the error is unchanged.
func secretSanRefusal(refusal error, secretSan bool) error {
	if !secretSan {
		return refusal
	}
	return fmt.Errorf("--secret-san cannot check this program, and the native build has no shadow checker: %w", refusal)
}

func runVM(m *Module, a *Analysis, opts RunOptions, stdout, stderr io.Writer, args []string) (int, error) {
	code, err := vm.Run(a.Prog, vm.Options{Args: args, Stdin: opts.Stdin, Cwd: m.cwdFor(opts.Cwd), NoAccel: opts.NoAccel, SecretSan: opts.SecretSan, FaultInjectAt: opts.FaultInjectAt}, stdout, stderr)
	if err != nil {
		var u *vm.Unsupported
		if errors.As(err, &u) && nativeOnlyRefusal(u.What) {
			return 1, fmt.Errorf("%s: native-only, run `kigumi build` instead", u.Text())
		}
		return 1, fmt.Errorf("%w", err)
	}
	return code, nil
}

// RunTests type-checks a module loaded with tests and runs its test blocks on the VM.
func RunTests(m *Module, stdout, stderr io.Writer) (int, error) {
	return RunTestsWith(m, RunOptions{}, stdout, stderr)
}

// RunTestsWith is RunTests with explicit options.
func RunTestsWith(m *Module, opts RunOptions, stdout, stderr io.Writer) (int, error) {
	a, err := Analyze(m)
	if err != nil {
		return 1, err
	}
	a.Snapshot()
	if a.Res.HasErrors() {
		io.WriteString(stderr, a.Res.Render())
		return 1, nil
	}
	if ok, why := vm.SupportsTestsRun(a.Prog); !ok {
		return 1, vmRefusalError(why)
	}
	failed, err := vm.RunTests(a.Prog, vm.Options{Stdin: opts.Stdin, Cwd: m.cwdFor(opts.Cwd), NoAccel: opts.NoAccel, DenySignals: true, DenyExit: true, SecretSan: opts.SecretSan, FaultInjectAt: opts.FaultInjectAt}, stdout, stderr)
	if err != nil {
		return 1, fmt.Errorf("%w", err)
	}
	if failed > 0 {
		return 1, nil
	}
	return 0, nil
}
