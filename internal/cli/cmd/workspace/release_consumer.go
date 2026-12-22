package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kigumi/internal/toolchain/artifact"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/policy"
	releaseplan "kigumi/internal/toolchain/workspace/release"
)

func (r releaseRunner) consumer(v releaseplan.Validation, opts driver.LoadOptions) ([]releaseplan.Check, error) {
	discover := opts
	discover.AllPackages = true
	m, err := driver.LoadModule(v.Root, discover)
	check := releaseplan.Check{Name: "consumer imports", Status: "failed", Command: []string{"check", "--release", v.Root}}
	if err != nil {
		check.Detail = err.Error()
		return []releaseplan.Check{check}, nil
	}
	wanted := map[string]bool{}
	for _, t := range v.Targets {
		wanted[t.Name] = true
	}
	var packages []string
	for name, p := range m.Packages {
		if wanted[p.Module] && !p.Std {
			packages = append(packages, name)
		}
	}
	sort.Strings(packages)
	if len(packages) == 0 {
		check.Status = "not-run"
		check.Detail = "no importable package was found for the publication targets"
		return []releaseplan.Check{check}, nil
	}
	var source strings.Builder
	for i, name := range packages {
		fmt.Fprintf(&source, "import release%d from %s\n", i, name)
	}
	source.WriteString("fn main() {}\n")
	if err = os.WriteFile(filepath.Join(v.Root, "smoke.kg"), []byte(source.String()), 0o644); err != nil {
		return nil, err
	}
	opts.Entry = "smoke.kg"
	m, err = driver.LoadModule(v.Root, opts)
	if err != nil {
		check.Detail = err.Error()
		return []releaseplan.Check{check}, nil
	}
	log, err := os.Create(filepath.Join(v.Output, "consumer.log"))
	if err != nil {
		return nil, err
	}
	defer log.Close()
	check.Evidence = struct {
		Imports   []string `json:"imports"`
		Toolchain any      `json:"toolchain"`
	}{packages, r.evidence(m)}
	findings := policy.Evaluate(m.Violations, policy.Release(), driver.LinkIdentityViolations(m, r.target)...)
	fmt.Fprint(log, findings.Render())
	if findings.HasErrors() {
		check.Detail = "release policy failed; see consumer.log"
		return []releaseplan.Check{check}, nil
	}
	res, err := driver.Check(m)
	if err != nil {
		check.Detail = err.Error()
		return []releaseplan.Check{check}, nil
	}
	fmt.Fprint(log, res.Render())
	if res.HasErrors() {
		check.Detail = "consumer import check failed; see consumer.log"
		return []releaseplan.Check{check}, nil
	}
	check.Status = "passed"
	checks := []releaseplan.Check{check}
	host := v.Compiler.HostOrAmbient()
	if r.target.Archive() || r.target.OS != host.OS || r.target.Arch != host.Arch {
		return append(checks, releaseplan.Check{Name: "consumer execution", Status: "not-run", Detail: "no execution runner for this target"}), nil
	}
	vm := releaseplan.Check{Name: "consumer VM smoke", Status: "passed", Command: []string{"run", filepath.Join(v.Root, "smoke.kg")}}
	if code, err := driver.RunWith(m, driver.RunOptions{Cwd: v.Output}, log, log, nil); err != nil || code != 0 {
		vm.Status = "failed"
		vm.Detail = fmt.Sprintf("exit %d: %v", code, err)
	}
	checks = append(checks, vm)
	native := releaseplan.Check{Name: "consumer native smoke", Status: "failed", Command: []string{"build", "--release", filepath.Join(v.Root, "smoke.kg")}}
	exe := filepath.Join(v.Output, "consumer-native")
	if host.OS == "windows" {
		exe += ".exe"
	}
	var build driver.BuildReport
	ok, err := driver.BuildWith(m, exe, log, driver.BuildOptions{Target: r.target, Env: r.env, Report: &build})
	native.Evidence = build
	if err != nil || !ok {
		native.Detail = fmt.Sprintf("native build: %v; see consumer.log", err)
		return append(checks, native), nil
	}
	fingerprint, present, err := artifact.ReadFingerprintSidecar(exe)
	if err != nil || !present {
		native.Detail = fmt.Sprintf("native fingerprint unavailable: %v", err)
		return append(checks, native), nil
	}
	native.Evidence = struct {
		Build       driver.BuildReport   `json:"build"`
		Fingerprint artifact.Fingerprint `json:"fingerprint"`
	}{build, fingerprint}
	ctx, cancel := context.WithTimeout(v.Context, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Dir = v.Output
	cmd.Env = r.env
	cmd.Stdout, cmd.Stderr = log, log
	native.Command = append(native.Command, "&&", exe)
	if err = cmd.Run(); err != nil {
		native.Detail = err.Error()
	} else {
		native.Status = "passed"
	}
	return append(checks, native), nil
}
