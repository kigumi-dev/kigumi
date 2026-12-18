package vm_test

import (
	"reflect"
	"testing"
)

func TestEvalBuildRunArtifactEnvironment(t *testing.T) {
	t.Parallel()
	g, err := evalBuild(t, `import build from std/build
fn configure(b: build.Builder) -> Void! {
    let oldTool = b.executable("old-writer", "cmd/writer", b.hostTarget())?
    let old = b.runArtifact(oldTool, Array.of("$out:0"), Array.empty[build.FilePath](), Array.of("old.txt"))?
    let tool = b.executable("writer", "cmd/writer", b.hostTarget())?
    let configured = b.runArtifactWithEnv(tool, Array.of("$out:0"), Array.empty[build.FilePath](), Array.of("new.txt"), env: Array.of("SDK_ROOT", "PKG_CONFIG_PATH"))?
}
`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.ToolSteps) != 2 {
		t.Fatalf("steps: %+v", g.ToolSteps)
	}
	if len(g.ToolSteps[0].EnvNames) != 0 || !reflect.DeepEqual(g.ToolSteps[1].EnvNames, []string{"SDK_ROOT", "PKG_CONFIG_PATH"}) {
		t.Fatalf("environments: %+v", g.ToolSteps)
	}
}
