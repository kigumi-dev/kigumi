package driver

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/buildgraph"
)

func TestFrameworkToolOptions(t *testing.T) {
	t.Parallel()
	fd, ds := ParseFrameworkFile(token.NewFile("kigumi.framework.kg", []byte(`
Framework { name: "test/tools", version: "1" }
Tool { name: "cc", program: "tools/cc", args: ["compile", "path with spaces"], env: ["PKG_CONFIG_PATH", "NIX_CFLAGS_COMPILE"] }
`)))
	if len(ds) != 0 {
		t.Fatalf("diagnostics: %v", ds)
	}
	tp := fd.Tools["cc"]
	if !reflect.DeepEqual(tp.Args, []string{"compile", "path with spaces"}) || !reflect.DeepEqual(tp.EnvNames, []string{"PKG_CONFIG_PATH", "NIX_CFLAGS_COMPILE"}) {
		t.Fatalf("tool: %+v", tp)
	}
	rg := &ResolvedGraph{Graph: &buildgraph.Graph{Frameworks: []buildgraph.FrameworkRef{{Name: fd.Name}}}, Frameworks: []FrameworkDescriptor{fd}}
	plan := PlanJSON(rg, nil)
	for _, value := range []string{`"args"`, `"env"`, `"PKG_CONFIG_PATH"`, `"path with spaces"`} {
		if !strings.Contains(plan, value) {
			t.Fatalf("plan lacks %s: %s", value, plan)
		}
	}
}

func TestFrameworkRejectsInvalidToolOptions(t *testing.T) {
	t.Parallel()
	for _, fields := range []string{
		`args: "cc"`, `args: [1]`, `args: ["x"; 2]`, `args: ["${value}"]`,
		`args: [], args: []`, `env: "PATH"`, `env: ["PATH=value"]`,
		`env: [""]`, `env: ["PATH", "PATH"]`, `env: ["0INVALID"]`,
		`env: ["KIGUMI_SECRET_key"]`, `env: ["KIGUMI_TARGET_SYS"]`,
	} {
		t.Run(fields, func(t *testing.T) {
			_, ds := ParseFrameworkFile(token.NewFile("kigumi.framework.kg", []byte(`Framework { name: "test" }
Tool { name: "cc", program: "cc", `+fields+` }`)))
			if len(ds) == 0 {
				t.Fatal("invalid options accepted")
			}
		})
	}
}

func TestFrameworkToolOptionsExecutionAndCache(t *testing.T) {
	t.Parallel()
	r := newToolRun(t, "1")
	fd, ds := ParseFrameworkFile(token.NewFile("kigumi.framework.kg", []byte(`
Framework { name: "fw", version: "1" }
Tool { name: "copy", program: "`+r.script+`", args: ["prefix with spaces"], env: ["PKG_CONFIG_PATH"] }
`)))
	if len(ds) != 0 {
		t.Fatal(ds)
	}
	r.rg.Frameworks[0] = fd
	body := "#!/bin/sh\nmarker=$1\nshift\nprintf '%s|%s|%s' \"$marker\" \"$PKG_CONFIG_PATH\" \"$UNDECLARED\" > \"$1\"\necho run >> \"$2\"\n"
	if err := os.WriteFile(r.script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	r.opts.ToolEnvSource = []string{"PKG_CONFIG_PATH=/sdk one", "UNDECLARED=hidden"}
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	if got := r.readOutput(t); got != "prefix with spaces|/sdk one|" {
		t.Fatalf("output: %q", got)
	}
	r.opts.ToolEnvSource[1] = "UNDECLARED=changed"
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	if r.runs(t) != 1 {
		t.Fatal("undeclared environment changed the action")
	}
	r.opts.ToolEnvSource[0] = "PKG_CONFIG_PATH=/sdk two"
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	if r.runs(t) != 2 || r.readOutput(t) != "prefix with spaces|/sdk two|" {
		t.Fatal("declared environment did not change the action")
	}
	tp := fd.Tools["copy"]
	tp.Args = []string{"new prefix"}
	fd.Tools["copy"] = tp
	if err := r.run(t); err != nil {
		t.Fatal(err)
	}
	if r.runs(t) != 3 || r.readOutput(t) != "new prefix|/sdk two|" {
		t.Fatal("prefix arguments did not change the action")
	}
}

func TestDeclaredToolEnvDistinguishesUnsetAndEmpty(t *testing.T) {
	t.Parallel()
	if got := declaredToolEnv([]string{"SET=", "OTHER=hidden"}, []string{"UNSET", "SET"}); !reflect.DeepEqual(got, []string{"SET="}) {
		t.Fatalf("environment: %q", got)
	}
}
