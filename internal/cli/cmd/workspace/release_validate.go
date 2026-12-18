package workspace

import (
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/cli/session"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/policy"
	"kigumi/internal/toolchain/version"
	releaseplan "kigumi/internal/toolchain/workspace/release"
)

type releaseRunner struct {
	session      session.Session
	target       buildconfig.Target
	std, stdHash string
	env          []string
}

func (r releaseRunner) loadOptions(v releaseplan.Validation) (driver.LoadOptions, error) {
	deps, err := driver.ReadValidationDependencies(v.Root, v.LockPath)
	if err != nil {
		return driver.LoadOptions{}, err
	}
	return driver.LoadOptions{Compiler: v.Compiler, Validation: deps, StdRoot: r.std, Target: r.target, Policy: policy.Release(), NoLocal: true, Offline: true, ZigPath: session.ZigPath(), ZigHome: session.ZigHome()}, nil
}

func (r releaseRunner) validate(v releaseplan.Validation) ([]releaseplan.Check, error) {
	opts, err := r.loadOptions(v)
	if err != nil {
		return nil, err
	}
	if v.Graph.Kind == "consumer" {
		return r.consumer(v, opts)
	}
	log, err := os.Create(filepath.Join(v.Output, "check.log"))
	if err != nil {
		return nil, err
	}
	defer log.Close()
	m, err := driver.LoadModule(v.Root, opts)
	check := releaseplan.Check{Name: "source check", Status: "failed", Command: []string{"check", "--release", v.Root}}
	if err != nil {
		check.Detail = err.Error()
		return []releaseplan.Check{check}, nil
	}
	check.Evidence = r.evidence(m)
	findings := policy.Evaluate(m.Violations, policy.Release(), driver.LinkIdentityViolations(m, r.target)...)
	fmt.Fprint(log, findings.Render())
	if findings.HasErrors() {
		check.Detail = "release policy failed; see check.log"
		return []releaseplan.Check{check}, nil
	}
	res, err := driver.Check(m)
	if err != nil {
		check.Detail = err.Error()
		return []releaseplan.Check{check}, nil
	}
	fmt.Fprint(log, res.Render())
	if res.HasErrors() {
		check.Detail = "type checking failed; see check.log"
		return []releaseplan.Check{check}, nil
	}
	if bf, ok, err := driver.CheckBuildFile(v.Root, opts); err != nil {
		check.Detail = err.Error()
		return []releaseplan.Check{check}, nil
	} else if ok {
		fmt.Fprint(log, bf.Render())
		if bf.HasErrors() {
			check.Detail = "build.kg failed; see check.log"
			return []releaseplan.Check{check}, nil
		}
	}
	check.Status = "passed"
	checks := []releaseplan.Check{check}
	host := v.Compiler.HostOrAmbient()
	if r.target.Bare() || r.target.OS != host.OS || r.target.Arch != host.Arch {
		return append(checks, releaseplan.Check{Name: "source tests", Status: "not-run", Detail: "no execution runner for this target"}), nil
	}
	opts.Test = true
	tests, err := driver.LoadModule(v.Root, opts)
	if err != nil {
		return append(checks, releaseplan.Check{Name: "source tests", Status: "failed", Detail: err.Error()}), nil
	}
	vmCheck, vmEvents := r.tests(v, tests, false)
	nativeCheck, nativeEvents := r.tests(v, tests, true)
	if vmCheck.Status == "skipped" && nativeCheck.Status == "passed" && coveredNative(vmEvents, nativeEvents) {
		vmCheck.Status = "covered-by-native"
		vmCheck.Detail = "native-only VM cases passed in the native run"
	}
	return append(checks, vmCheck, nativeCheck), nil
}

func (r releaseRunner) evidence(m *driver.Module) any {
	zig, err := driver.RuntimeZigVersion(m)
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	return struct {
		Compiler    version.Provenance   `json:"compiler"`
		Std         string               `json:"stdHash"`
		Fingerprint any                  `json:"fingerprint"`
		Native      []driver.NativeInput `json:"nativeInputs"`
		ToolError   string               `json:"toolError,omitempty"`
	}{version.Current(), r.stdHash, driver.CurrentFingerprint(r.target, zig), m.NativeInputs, detail}
}
