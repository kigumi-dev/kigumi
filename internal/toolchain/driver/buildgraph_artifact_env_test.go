package driver_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/buildgraph"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

func TestBuildProgramRunArtifactEnvironment(t *testing.T) {
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	t.Setenv("KIGUMI_ARTIFACT_INPUT", "before configure")
	t.Setenv("KIGUMI_ARTIFACT_HIDDEN", "must remain hidden")
	t.Setenv("KIGUMI_ARTIFACT_EMPTY", "")
	t.Setenv("KIGUMI_ARTIFACT_UNSET", "")
	if err := os.Unsetenv("KIGUMI_ARTIFACT_UNSET"); err != nil {
		t.Fatal(err)
	}
	root, out := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cmd", "writer"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "mod.kg", manifest("artifactenv", ""))
	writeFile(t, root, "cmd/writer/main.kg", []byte(`import fs from std/fs
import {Path} from std/path
let input = host.env("KIGUMI_ARTIFACT_INPUT") || "unset"
let hidden = host.env("KIGUMI_ARTIFACT_HIDDEN") || "unset"
let empty = host.env("KIGUMI_ARTIFACT_EMPTY") || "unset"
let absent = host.env("KIGUMI_ARTIFACT_UNSET") || "unset"
let output = host.args().get(1) || "missing"
host.files().writeText(Path.fromString(output)?, "${input}|${hidden}|${empty}|${absent}")?
`))
	writeFile(t, root, "build.kg", []byte(`import build from std/build
fn configure(b: build.Builder) -> Void! {
    let tool = b.executable("writer", "cmd/writer", b.hostTarget())?
    let configured = b.runArtifactWithEnv(tool, Array.of("$out:0"), Array.empty[build.FilePath](), Array.of("new.txt"), Array.of("KIGUMI_ARTIFACT_INPUT", "KIGUMI_ARTIFACT_EMPTY", "KIGUMI_ARTIFACT_UNSET"))?
}
`))
	std, err := filepath.Abs("../../../std")
	if err != nil {
		t.Fatal(err)
	}
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil || !ok {
		t.Fatalf("load: %v, found %v", err, ok)
	}
	g, err := p.Run(buildconfig.HostTarget(), nil, out)
	if err != nil {
		t.Fatal(err)
	}
	rg, err := driver.ResolveGraph(testCompiler(), g, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan := driver.PlanJSON(rg, nil)
	if !strings.Contains(plan, `"env"`) || !strings.Contains(plan, "KIGUMI_ARTIFACT_INPUT") || strings.Contains(plan, "before configure") || strings.Contains(plan, "must remain hidden") {
		t.Fatalf("environment plan: %s", plan)
	}
	t.Setenv("KIGUMI_ARTIFACT_INPUT", "execution value with spaces")
	var stderr bytes.Buffer
	if err := driver.ExecuteGraph(p, rg, out, driver.ExecOptions{ToolEnvSource: os.Environ()}, &stderr); err != nil {
		t.Fatalf("execute: %v\n%s", err, stderr.String())
	}
	got, err := os.ReadFile(filepath.Join(out, "new.txt"))
	if want := "execution value with spaces|unset||unset"; err != nil || string(got) != want {
		t.Errorf("new.txt: %q, %v; want %q", got, err, want)
	}
	if after := driver.PlanJSON(rg, nil); after != plan || strings.Contains(stderr.String(), "execution value with spaces") {
		t.Fatalf("environment values entered plan or log: %s\n%s", after, stderr.String())
	}
}

func TestRunArtifactEnvironmentNames(t *testing.T) {
	t.Parallel()
	for _, names := range [][]string{
		{"NAME=value"}, {""}, {"0INVALID"}, {"NAME", "NAME"},
		{"KIGUMI_SECRET_key"}, {"KIGUMI_TARGET_SYS"}, {"kigumi_target_sys"},
	} {
		t.Run(strings.Join(names, ","), func(t *testing.T) {
			g := &buildgraph.Graph{
				Artifacts: []*buildgraph.Artifact{{ID: 0, Name: "writer", Kind: "executable"}},
				ToolSteps: []buildgraph.ToolStep{{ID: 0, Kind: "artifact", Artifact: 0, EnvNames: names}},
			}
			_, err := driver.ResolveGraph(testCompiler(), g, nil)
			if err == nil || !strings.Contains(err.Error(), "runArtifact writer") || !strings.Contains(err.Error(), "Array.of") {
				t.Fatalf("invalid names %q: %v", names, err)
			}
		})
	}
}
