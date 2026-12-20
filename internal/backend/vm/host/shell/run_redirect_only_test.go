package shell

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
)

// A stage with no argv (only redirects) must still run its redirections and
// count as a stage, in both the capturing and foreground runners.
func TestRedirectOnlyStageAppliesRedirects(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, cwd, target string) ([]int, []byte, error)
	}{
		{"capture", func(t *testing.T, cwd, target string) ([]int, []byte, error) {
			plan := &Plan{Stages: []Stage{{Redirs: []Redirect{{Op: syntax.RedirOut, Fd: 1, Target: target}}}}}
			stdout, _, statuses, err := Run(plan, cwd)
			return statuses, stdout, err
		}},
		{"here", func(t *testing.T, cwd, target string) ([]int, []byte, error) {
			plan := &Plan{Stages: []Stage{{Redirs: []Redirect{{Op: syntax.RedirOut, Fd: 1, Target: target}}}}}
			var out, errOut bytes.Buffer
			statuses, err := RunHere(plan, cwd, strings.NewReader("ignored"), &out, &errOut)
			if err == nil && errOut.Len() != 0 {
				err = &redirectTestError{errOut.String()}
			}
			return statuses, out.Bytes(), err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cwd := t.TempDir()
			target := filepath.Join(cwd, "redir.txt")
			if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			statuses, stdout, err := tc.run(t, cwd, "redir.txt")
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if len(statuses) != 1 || statuses[0] != 0 {
				t.Fatalf("statuses = %v, want [0]", statuses)
			}
			if len(stdout) != 0 {
				t.Fatalf("stdout = %q, want empty", stdout)
			}
			data, err := os.ReadFile(target)
			if err != nil {
				t.Fatalf("redirect target: %v", err)
			}
			if len(data) != 0 {
				t.Fatalf("redirect target = %q, want truncated empty", data)
			}
		})
	}
}

type redirectTestError struct{ text string }

func (e *redirectTestError) Error() string { return e.text }

// A redirect-only stage in the middle of a pipeline still closes its pipeline
// output, so the next stage sees EOF and the redirect target is created.
func TestRedirectOnlyStageInPipeline(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX printf and cat")
	}
	cwd := t.TempDir()
	plan := &Plan{Stages: []Stage{
		{Argv: []string{"printf", "abc"}},
		{Redirs: []Redirect{{Op: syntax.RedirOut, Fd: 1, Target: "middle.txt"}}},
		{Argv: []string{"cat"}},
	}}
	stdout, _, statuses, err := Run(plan, cwd)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(statuses) != 3 {
		t.Fatalf("statuses = %v, want one per stage", statuses)
	}
	if len(stdout) != 0 {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	data, err := os.ReadFile(filepath.Join(cwd, "middle.txt"))
	if err != nil {
		t.Fatalf("redirect target: %v", err)
	}
	if len(data) != 0 {
		t.Fatalf("redirect target = %q, want empty", data)
	}
}
