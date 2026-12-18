package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/vcs"
)

type Options struct {
	Context                                      context.Context
	Repository, WorkspaceFile, Candidate, Output string
	Tags                                         []string
	Compiler                                     buildconfig.CompilerOptions
	Git                                          vcs.Git
	Log                                          io.Writer
	Validate                                     func(Validation) ([]Check, error)
}

type Plan struct {
	FormatVersion int      `json:"formatVersion"`
	Candidate     string   `json:"candidate"`
	Tree          string   `json:"tree"`
	Workspace     string   `json:"workspace"`
	Status        string   `json:"status"`
	Targets       []Target `json:"targets"`
	Graphs        []Graph  `json:"graphs"`
	Checks        []Check  `json:"checks"`
	Problems      []string `json:"problems,omitempty"`
}

type Target struct {
	Member   string `json:"member"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Subdir   string `json:"subdir"`
	Version  string `json:"version"`
	Ref      string `json:"ref"`
	Previous string `json:"previous,omitempty"`
	Manifest string `json:"manifest"`
}

type Graph struct {
	ID          string                  `json:"id"`
	Kind        string                  `json:"kind"`
	Members     []string                `json:"members"`
	Lock        string                  `json:"lock"`
	LockDigest  string                  `json:"lockDigest"`
	Bindings    []module.LockBinding    `json:"bindings"`
	Resolutions []module.LockResolution `json:"resolutions"`
	Sources     []module.LockSource     `json:"sources"`
}

type Check struct {
	Graph    string   `json:"graph"`
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Command  []string `json:"command"`
	Detail   string   `json:"detail,omitempty"`
	Evidence any      `json:"evidence,omitempty"`
}

type Validation struct {
	Context                context.Context
	Graph                  Graph
	Root, LockPath, Output string
	Compiler               buildconfig.CompilerOptions
	Targets                []Target
}

type IncompleteError struct{ Reason string }

func (e *IncompleteError) Error() string { return "release validation incomplete: " + e.Reason }

func Run(opts Options) (*Plan, error) {
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	opts.Git.Env = isolatedGitEnv(opts.Git.Env)
	if opts.Log == nil {
		opts.Log = io.Discard
	}
	p := &Plan{FormatVersion: 1, Candidate: opts.Candidate, Status: "incomplete", Targets: []Target{}, Graphs: []Graph{}, Checks: []Check{}}
	c := candidate{opts: opts, plan: p}
	err := c.prepare()
	if err == nil {
		err = c.resolve()
	}
	if err != nil {
		p.Problems = append(p.Problems, err.Error())
	}
	if c.scratch != "" {
		if verifyErr := c.unchanged(); verifyErr != nil {
			p.Problems = append(p.Problems, verifyErr.Error())
			if err == nil {
				err = verifyErr
			}
		}
		os.RemoveAll(c.scratch)
	}
	if err != nil {
		var incomplete *IncompleteError
		if !errors.As(err, &incomplete) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			p.Status = "failed"
		}
	}
	if err == nil {
		p.Status = "complete"
		for _, check := range p.Checks {
			if check.Status == "failed" {
				p.Status = "failed"
				break
			}
			if check.Status != "passed" && check.Status != "covered-by-native" {
				p.Status = "incomplete"
			}
		}
		if p.Status == "failed" {
			err = fmt.Errorf("release validation failed; see the recorded checks")
		}
		if p.Status == "incomplete" {
			err = &IncompleteError{Reason: "one or more required checks did not run"}
		}
	}
	if c.output != "" {
		data, encodeErr := json.MarshalIndent(p, "", "  ")
		if encodeErr == nil {
			encodeErr = os.WriteFile(filepath.Join(c.output, "plan.json"), append(data, '\n'), 0o644)
		}
		if encodeErr != nil && err == nil {
			err = encodeErr
		}
	}
	return p, err
}

func (c *candidate) validate(v Validation) error {
	if c.opts.Validate == nil {
		c.plan.Checks = append(c.plan.Checks, Check{Graph: v.Graph.ID, Name: "required tests", Status: "not-run", Detail: "no validation runner configured"})
		return nil
	}
	checks, err := c.opts.Validate(v)
	if len(checks) == 0 && err == nil {
		return fmt.Errorf("validation runner returned no checks for %s", v.Graph.ID)
	}
	for i := range checks {
		checks[i].Graph = v.Graph.ID
	}
	c.plan.Checks = append(c.plan.Checks, checks...)
	return err
}
