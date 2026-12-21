// e2e_*.go implements the end-to-end benchmark runner.
package bench

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"kigumi/internal/devkit/hosttool"
	"kigumi/internal/toolchain/version"
)

// E2EOptions configures RunE2E.
type E2EOptions struct {
	// RepoRoot holds go.mod and the kigumi main package.
	RepoRoot string
	// Module is the Kigumi module or example to check, build and run.
	Module  string
	StdRoot string
	// Cwd resolves a relative RepoRoot; empty requires RepoRoot to be absolute.
	Cwd string
	// WorkDir holds the built compiler and the build artifact; the caller
	// owns its lifetime.
	WorkDir string
	// Env is the environment the check phases inherit before the cache overrides.
	Env []string
	// Lookup finds the go tool; nil finds nothing.
	Lookup hosttool.Lookup
}

// RunE2E builds the compiler once, measures each phase, and writes one
// E2EEvent per phase as JSON Lines to w, stopping at the first error.
func RunE2E(opts E2EOptions, w io.Writer) error {
	enc := json.NewEncoder(w)
	toolchainCommit := version.Current().Commit
	emit := func(phase string, dur time.Duration, extra func(*E2EEvent)) error {
		e := E2EEvent{
			FormatVersion: E2EFormatVersion, Kind: "e2e-bench", Phase: phase, Module: opts.Module,
			Timestamp: time.Now().UTC(), DurationMS: float64(dur.Microseconds()) / 1000, OK: true,
			OS: runtime.GOOS, Arch: runtime.GOARCH, NumCPU: runtime.NumCPU(), ToolchainBuild: toolchainCommit,
		}
		if extra != nil {
			extra(&e)
		}
		if err := enc.Encode(e); err != nil {
			return fmt.Errorf("write %s event: %w", phase, err)
		}
		return nil
	}
	fail := func(phase string, dur time.Duration, cause error) error {
		err := fmt.Errorf("%s: %w", phase, cause)
		if werr := emit(phase, dur, func(e *E2EEvent) { e.OK = false; e.Error = cause.Error() }); werr != nil {
			return errors.Join(err, werr)
		}
		return err
	}

	start := time.Now()
	repoRoot := opts.RepoRoot
	if !filepath.IsAbs(repoRoot) {
		if opts.Cwd == "" {
			return fail("compiler-build", time.Since(start), fmt.Errorf("resolve repo root %s: working directory is empty", repoRoot))
		}
		repoRoot = filepath.Join(opts.Cwd, repoRoot)
	}
	workDir := opts.WorkDir
	if !filepath.IsAbs(workDir) {
		workDir = filepath.Join(repoRoot, workDir)
	}
	exe := filepath.Join(workDir, "kigumi-e2e")
	if opts.Lookup == nil {
		return fail("compiler-build", time.Since(start), fmt.Errorf("go not found: no tool search path given"))
	}
	goTool, err := opts.Lookup("go")
	if err != nil {
		return fail("compiler-build", time.Since(start), err)
	}
	build := exec.Command(goTool, "build", "-o", exe, ".")
	build.Dir = repoRoot
	if out, err := build.CombinedOutput(); err != nil {
		return fail("compiler-build", time.Since(start), fmt.Errorf("%w\n%s", err, out))
	}
	if err := emit("compiler-build", time.Since(start), nil); err != nil {
		return err
	}

	cacheRoot := filepath.Join(workDir, "cache")
	checkEnv := withEnv(opts.Env,
		"KIGUMI_PKG_CACHE="+filepath.Join(cacheRoot, "pkg"),
		"XDG_CACHE_HOME="+filepath.Join(cacheRoot, "xdg"),
	)
	for _, phase := range []string{"check-cold", "check-warm"} {
		if phase == "check-cold" {
			if err := os.RemoveAll(cacheRoot); err != nil {
				return fail(phase, 0, err)
			}
		}
		dur, rss, err := runPhase(exe, repoRoot, checkEnv, "--std", opts.StdRoot, "check", opts.Module)
		if err != nil {
			return fail(phase, dur, err)
		}
		if err := emit(phase, dur, func(e *E2EEvent) { e.MaxRSSKiB = rss }); err != nil {
			return err
		}
	}

	artifact := filepath.Join(workDir, "e2e-artifact")
	dur, rss, err := runPhase(exe, repoRoot, nil, "--std", opts.StdRoot, "build", "-o", artifact, opts.Module)
	if err != nil {
		return fail("build-link", dur, err)
	}
	var size int64
	if st, statErr := os.Stat(artifact); statErr == nil {
		size = st.Size()
	}
	if err := emit("build-link", dur, func(e *E2EEvent) { e.MaxRSSKiB = rss; e.ArtifactBytes = size }); err != nil {
		return err
	}

	dur, rss, err = runPhase(artifact, repoRoot, nil)
	if err != nil {
		return fail("run", dur, err)
	}
	if err := emit("run", dur, func(e *E2EEvent) { e.MaxRSSKiB = rss }); err != nil {
		return err
	}
	return nil
}

func withEnv(env []string, assignments ...string) []string {
	replace := make(map[string]bool, len(assignments))
	for _, a := range assignments {
		if key, _, ok := strings.Cut(a, "="); ok {
			replace[key] = true
		}
	}
	out := make([]string, 0, len(env)+len(assignments))
	for _, e := range env {
		if key, _, ok := strings.Cut(e, "="); ok && replace[key] {
			continue
		}
		out = append(out, e)
	}
	return append(out, assignments...)
}

// runPhase runs exe, timing it and reading its peak RSS afterward.
func runPhase(exe, dir string, env []string, args ...string) (time.Duration, int64, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	start := time.Now()
	err := cmd.Run()
	dur := time.Since(start)
	if err != nil {
		return dur, 0, fmt.Errorf("%w\n%s", err, stderr.String())
	}
	return dur, maxRSSKiB(cmd), nil
}
