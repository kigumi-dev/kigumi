package driver

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"kigumi/internal/toolchain/buildgraph"
)

func TestRunArtifactEnvironmentCache(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell fixture")
	}
	r := newToolRun(t, "1")
	r.rg.Graph.Artifacts = []*buildgraph.Artifact{{ID: 0, Name: "writer", Kind: "executable"}}
	r.rg.Graph.Frameworks, r.rg.Frameworks = nil, nil
	step := &r.rg.Graph.ToolSteps[0]
	step.Kind, step.Artifact, step.Tool = "artifact", 0, ""
	step.EnvNames = []string{"ARTIFACT_INPUT"}
	program := filepath.Join(r.outDir, "writer")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nprintf '%s|%s' \"${ARTIFACT_INPUT-unset}\" \"${ARTIFACT_HIDDEN-unset}\" > \"$1\"\necho run >> \"$2\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		env  []string
		want string
		runs int
	}{
		{[]string{"ARTIFACT_INPUT=one", "ARTIFACT_HIDDEN=hidden"}, "one|unset", 1},
		{[]string{"ARTIFACT_HIDDEN=changed", "ARTIFACT_INPUT=one"}, "one|unset", 1},
		{[]string{"ARTIFACT_INPUT=two"}, "two|unset", 2},
		{[]string{"ARTIFACT_INPUT="}, "|unset", 3},
		{nil, "unset|unset", 4},
	} {
		r.opts.ToolEnvSource = tc.env
		if err := r.run(t); err != nil {
			t.Fatal(err)
		}
		if got, runs := r.readOutput(t), r.runs(t); got != tc.want || runs != tc.runs {
			t.Fatalf("environment %q: output %q after %d runs, want %q after %d", tc.env, got, runs, tc.want, tc.runs)
		}
	}
}
