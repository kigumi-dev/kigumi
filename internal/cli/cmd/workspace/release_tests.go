package workspace

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kigumi/internal/toolchain/driver"
	releaseplan "kigumi/internal/toolchain/workspace/release"
)

type releaseTestEvent struct {
	Type    string `json:"type"`
	ID      string `json:"id,omitempty"`
	Message string `json:"message,omitempty"`
	Total   int    `json:"total"`
	Passed  int    `json:"passed"`
	Failed  int    `json:"failed"`
	Skipped int    `json:"skipped"`
}

func (r releaseRunner) tests(v releaseplan.Validation, m *driver.Module, native bool) (releaseplan.Check, []releaseTestEvent) {
	name := "vm"
	opts := driver.TestRunOptions{RunOptions: driver.RunOptions{Cwd: v.Output}, JSON: true, PerTestTimeout: time.Minute, SuiteTimeout: 5 * time.Minute}
	if native {
		name = "native"
		opts.Native = &driver.BuildOptions{Target: r.target, Env: r.env}
	}
	check := releaseplan.Check{Name: "source tests " + name, Status: "failed", Command: []string{"test", "--json", "--timeout=1m", "--suite-timeout=5m", v.Root}}
	if native {
		check.Command = append(check.Command, "--native")
	}
	out, err := os.OpenFile(filepath.Join(v.Output, "tests-"+name+".jsonl"), os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
	if err != nil {
		check.Detail = err.Error()
		return check, nil
	}
	defer out.Close()
	log, err := os.Create(filepath.Join(v.Output, "tests-"+name+".stderr"))
	if err != nil {
		check.Detail = err.Error()
		return check, nil
	}
	defer log.Close()
	var builds *releaseNativeBuilds
	if native {
		builds, err = openReleaseNativeBuilds(v.Output)
		if err != nil {
			check.Detail = err.Error()
			return check, nil
		}
		defer builds.close()
		opts.NativeBuildEvidence = builds.record
	}
	code, err := driver.RunTestsReportingWith(m, opts, out, log)
	if closeErr := builds.close(); err == nil {
		err = closeErr
	}
	check.Evidence = builds.evidence(releaseTestEvent{})
	if err != nil {
		check.Detail = err.Error()
		return check, nil
	}
	if code != 0 {
		check.Detail = fmt.Sprintf("exit %d; see tests-%s.jsonl", code, name)
		return check, nil
	}
	if _, err = out.Seek(0, 0); err != nil {
		check.Detail = err.Error()
		return check, nil
	}
	var events []releaseTestEvent
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 4096), 4<<20)
	summary := false
	for scan.Scan() {
		var event releaseTestEvent
		if err = json.Unmarshal(scan.Bytes(), &event); err != nil {
			check.Detail = err.Error()
			return check, events
		}
		events = append(events, event)
		if event.Type == "suiteEnd" {
			summary = true
			check.Evidence = builds.evidence(event)
			check.Status = "passed"
			if event.Skipped > 0 {
				check.Status = "skipped"
			}
			if event.Failed > 0 {
				check.Status = "failed"
			}
		}
	}
	if err = scan.Err(); err != nil {
		check.Status = "failed"
		check.Detail = err.Error()
	}
	if !summary {
		check.Status = "not-run"
		check.Detail = "test runner emitted no suite summary"
	}
	if check.Status == "passed" {
		if err := builds.verify(events); err != nil {
			check.Status = "failed"
			check.Detail = err.Error()
		}
	}
	return check, events
}

func coveredNative(vm, native []releaseTestEvent) bool {
	passed := map[string]bool{}
	for _, e := range native {
		if e.Type == "testPass" {
			passed[e.ID] = true
		}
	}
	skipped := false
	for _, e := range vm {
		if e.Type == "testSkip" {
			skipped = true
			if !strings.Contains(e.Message, "native-only") || !passed[e.ID] {
				return false
			}
		}
	}
	return skipped
}
