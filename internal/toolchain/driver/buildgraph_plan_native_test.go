package driver_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/artifact"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
)

type plannedNative struct {
	Artifacts []struct {
		Native      []driver.NativeInput `json:"native"`
		Fingerprint struct {
			NativeDigest string `json:"nativeDigest"`
		} `json:"fingerprint"`
	} `json:"artifacts"`
}

func loadArtifactPlan(t *testing.T, root, out string) plannedNative {
	t.Helper()
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil || !ok {
		t.Fatalf("load build.kg: %v %v", ok, err)
	}
	g, err := p.Run(buildconfig.HostTarget(), nil, out)
	if err != nil {
		t.Fatal(err)
	}
	rg, err := driver.ResolveGraph(testCompiler(), g, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, stats := driver.PlanJSONWithStats(rg, p)
	if len(stats.EntryErrors) != 0 {
		t.Fatalf("plan errors: %v", stats.EntryErrors)
	}
	var plan plannedNative
	if err := json.Unmarshal([]byte(raw), &plan); err != nil || len(plan.Artifacts) != 1 {
		t.Fatalf("plan decode: %v\n%s", err, raw)
	}
	return plan
}

func TestPlanIncludesAddedSourceInputAndDigest(t *testing.T) {
	t.Parallel()
	root, out := t.TempDir(), t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mod.kg", "Module {\n    name: \"added\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n")
	write("main.kg", "extern(C) {\n    fn value() -> i32\n}\nprint \"${unsafe { value() }}\"\n")
	write("native/value.c", "int value(void) { return 41; }\n")
	write("build.kg", "import build from std/build\n\nfn configure(b: build.Builder) -> Void! {\n    let app = b.executable(\"app\", \"\", b.request().target())?\n    app.addSource(b.file(\"native/value.c\")?)\n}\n")
	first := loadArtifactPlan(t, root, out)
	art := first.Artifacts[0]
	if art.Fingerprint.NativeDigest == "" {
		t.Fatal("plan fingerprint has no nativeDigest for an addSource input")
	}
	found := false
	for _, in := range art.Native {
		if strings.HasSuffix(filepath.ToSlash(in.Path), "native/value.c") {
			found = true
			if len(in.Inputs) == 0 || in.Inputs[0].Digest == "" {
				t.Fatalf("addSource input has no content digest: %+v", in)
			}
		}
	}
	if !found {
		t.Fatalf("plan native inputs lack native/value.c: %+v", art.Native)
	}
	write("native/value.c", "int value(void) { return 42; }\n")
	second := loadArtifactPlan(t, root, out)
	if second.Artifacts[0].Fingerprint.NativeDigest == art.Fingerprint.NativeDigest {
		t.Fatal("editing the addSource file did not change the plan nativeDigest")
	}
	if testCompiler().CCompiler() == nil {
		return
	}
	std, _ := filepath.Abs("../../../std")
	p, ok, err := driver.LoadBuildProgram(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil || !ok {
		t.Fatalf("load build.kg: %v %v", ok, err)
	}
	g, err := p.Run(buildconfig.HostTarget(), nil, out)
	if err != nil {
		t.Fatal(err)
	}
	rg, err := driver.ResolveGraph(testCompiler(), g, nil)
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if err := driver.ExecuteGraph(p, rg, out, driver.ExecOptions{}, &stderr); err != nil {
		t.Fatalf("execute: %v\n%s", err, stderr.String())
	}
	fp, ok, err := artifact.ReadFingerprintSidecar(filepath.Join(out, "app"))
	if err != nil || !ok {
		t.Fatalf("sidecar: ok=%v err=%v", ok, err)
	}
	if fp.NativeDigest != second.Artifacts[0].Fingerprint.NativeDigest {
		t.Fatalf("plan nativeDigest = %s, sidecar nativeDigest = %s", second.Artifacts[0].Fingerprint.NativeDigest, fp.NativeDigest)
	}
}
