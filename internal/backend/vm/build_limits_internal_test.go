package vm

import (
	"io"
	"strings"
	"testing"

	mirbuild "kigumi/internal/compiler/mir/build"
	mirplan "kigumi/internal/compiler/mir/plan"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/buildgraph"
	"kigumi/internal/toolchain/contract/schema"
)

func TestEvalBuildInfiniteLoopHitsStepLimit(t *testing.T) {
	t.Parallel()
	src := `import build from std/build

fn configure(b: build.Builder) -> Void! {
    for true {
    }
}
`
	build := &sem.Package{Path: "build", Files: []*syntax.Tree{syntax.Parse(token.NewFile("build.kg", []byte(src)))}}
	res := sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), build), BuildProgram: "build"}, schema.GenerateDerive)
	if res.HasErrors() {
		t.Fatalf("check errors:\n%s", res.Render())
	}
	fn := res.PackageMember(res.PackageByPath("build"), "configure")
	prog := mirbuild.Program(res)
	if err := mirplan.Apply(prog, mirplan.Transform{Name: "plan-rc", Run: mirplan.RC}); err != nil {
		t.Fatalf("plan-rc: %v", err)
	}
	root, out := t.TempDir(), t.TempDir()
	_, err := evalBuild(prog, fn, buildgraph.Request{}, buildgraph.Roots{Roots: []string{root, out}, Host: buildgraph.Target{Sys: "posix"}}, io.Discard, io.Discard, 1000, comptimeDepthLimit)
	if err == nil || !strings.Contains(err.Error(), "step limit of 1000 steps") {
		t.Fatalf("infinite loop error = %v, want the step limit", err)
	}
}
