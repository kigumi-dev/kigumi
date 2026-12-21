package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/version"
)

func writeLocateManifest(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("Module { name: \"m\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLocateExplicitTargetBeatsCwdManifest(t *testing.T) {
	base := t.TempDir()
	cwd := filepath.Join(base, "a")
	target := filepath.Join(base, "b")
	writeLocateManifest(t, cwd, module.ManifestName)
	writeLocateManifest(t, target, module.ManifestName)
	got, ok, err := locateManifest([]string{"kigumi", "build", target}, Options{Cwd: cwd})
	if err != nil || !ok || got != filepath.Join(target, module.ManifestName) {
		t.Fatalf("locate = %q, %v, %v; want explicit target", got, ok, err)
	}
}

func TestLocateIgnoresFlagValuesAsTargets(t *testing.T) {
	base := t.TempDir()
	cwd := filepath.Join(base, "work")
	other := filepath.Join(base, "other")
	writeLocateManifest(t, cwd, module.ManifestName)
	writeLocateManifest(t, other, module.ManifestName)
	got, ok, err := locateManifest([]string{"kigumi", "build", "--std", other}, Options{Cwd: cwd})
	if err != nil || !ok || got != filepath.Join(cwd, module.ManifestName) {
		t.Fatalf("locate = %q, %v, %v; want cwd module only", got, ok, err)
	}
}

func TestLocateModuleCommandPrefersModOverWorkspace(t *testing.T) {
	dir := t.TempDir()
	writeLocateManifest(t, dir, module.ManifestName)
	writeLocateManifest(t, dir, module.WorkspaceFileName)
	got, ok, err := locateManifest([]string{"kigumi", "build", "."}, Options{Cwd: dir})
	if err != nil || !ok || got != filepath.Join(dir, module.ManifestName) {
		t.Fatalf("locate = %q, %v, %v; want module manifest", got, ok, err)
	}
	got, ok, err = locateManifest([]string{"kigumi", "workspace", "-C", dir, "list"}, Options{Cwd: dir})
	if err != nil || !ok || got != filepath.Join(dir, module.WorkspaceFileName) {
		t.Fatalf("workspace locate = %q, %v, %v; want workspace manifest", got, ok, err)
	}
}

func TestLocateStandaloneScriptManifestPath(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "tool.kg")
	if err := os.WriteFile(script, []byte("Toolchain {\n    kigumi: Kigumi { version: \">=0.1\" }\n}\nfn main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok, err := locateManifest([]string{"kigumi", "run", "tool.kg"}, Options{Cwd: dir})
	if err != nil || !ok || got != script {
		t.Fatalf("locate = %q, %v, %v; want standalone script", got, ok, err)
	}
}

func TestMaybeReexecSeesStandaloneScriptToolchainPin(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "tool.kg")
	if err := os.WriteFile(script, []byte("Toolchain {\n    kigumi: Kigumi { version: \">=99.0\" }\n}\nfn main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Cwd: dir, Home: t.TempDir(), Env: []string{"KIGUMI_TOOLCHAIN=auto", "KIGUMI_TOOLCHAIN_HOME=" + t.TempDir()}}
	var buf strings.Builder
	reexec, code, err := MaybeReexec([]string{"kigumi", "--offline", "run", "tool.kg"}, opts, &buf)
	if err != nil || reexec || code != 0 {
		t.Fatalf("script base-toolchain pin should warn without failing: reexec=%v code=%d err=%v", reexec, code, err)
	}
	if !strings.Contains(buf.String(), ">=99.0") || !strings.Contains(buf.String(), "offline") {
		t.Fatalf("script pin warning = %q", buf.String())
	}
}

func TestMaybeReexecSkipsHelpAndUnknownCommands(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, module.ManifestName), []byte("Module { name: \"m\" }\nToolchain { kigumi: Kigumi { version: \">=99.0\" } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Cwd: dir, Env: []string{"KIGUMI_TOOLCHAIN=auto"}}
	for _, args := range [][]string{
		{"kigumi", "--help"},
		{"kigumi", "build", "--help"},
		{"kigumi", "help", "build"},
		{"kigumi", "not-a-command"},
	} {
		reexec, code, err := MaybeReexec(args, opts, nil)
		if err != nil || reexec || code != 0 {
			t.Errorf("%v: reexec=%v code=%d err=%v; want no selection", args, reexec, code, err)
		}
	}
}

func TestParseInvocationKeepsScriptArgvOutOfManagerFlags(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		args    []string
		help    bool
		offline bool
		command string
	}{
		{[]string{"kigumi", "main.kg", "--help"}, false, false, "main.kg"},
		{[]string{"kigumi", "main.kg", "--offline"}, false, false, "main.kg"},
		{[]string{"kigumi", "run", "main.kg", "--help"}, false, false, "run"},
		{[]string{"kigumi", "run", "main.kg", "--offline"}, false, false, "run"},
		{[]string{"kigumi", "--offline", "run", "main.kg"}, false, true, "run"},
		{[]string{"kigumi", "build", "app", "--", "--offline"}, false, false, "build"},
	}
	for _, tc := range cases {
		inv, err := parseInvocation(tc.args, dir)
		if err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if inv.help != tc.help || inv.offline != tc.offline || inv.command != tc.command {
			t.Errorf("%v => command %q help=%v offline=%v; want command %q help=%v offline=%v", tc.args, inv.command, inv.help, inv.offline, tc.command, tc.help, tc.offline)
		}
	}
}

func TestManagerRecognizesEmitterCommands(t *testing.T) {
	dir := t.TempDir()
	for _, command := range []string{"emit-schema", "emit-c-header"} {
		inv, err := parseInvocation([]string{"kigumi", command, dir}, dir)
		if err != nil {
			t.Fatal(err)
		}
		if inv.unknown || inv.command != command || len(inv.targets) != 1 || inv.targets[0] != dir {
			t.Errorf("%s invocation = %+v", command, inv)
		}
	}
}

func TestCurrentSatisfiesTagRequiresExactTagAndRelease(t *testing.T) {
	tc := module.Toolchain{Kigumi: module.ToolchainKigumi{
		Version: ">=0.1",
		Source:  &module.ToolchainSource{Repo: "github.com/kigumi-dev/kigumi", Tag: "v0.1.0"},
	}}
	ok := version.Provenance{Release: "0.1.0", Tag: "v0.1.0", Commit: "sha1-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	if !currentSatisfies(tc, ok) {
		t.Fatal("exact tag and release should satisfy the pin")
	}
	pseudo := ok
	pseudo.Tag = "v0.0.0-20260101000000-aaaaaaaaaaaa"
	if currentSatisfies(tc, pseudo) {
		t.Fatal("pseudo-version tag must not satisfy an explicit tag pin")
	}
	dirty := ok
	dirty.Dirty = true
	if currentSatisfies(tc, dirty) {
		t.Fatal("dirty build must not satisfy a tag pin")
	}
}

func TestExplicitTagDoesNotAcceptSameReleaseDifferentCommit(t *testing.T) {
	opts := Options{Home: t.TempDir(), Env: []string{"KIGUMI_TOOLCHAIN_HOME=" + t.TempDir()}}
	p := version.Provenance{Release: "0.1.0", Commit: "sha1-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	_, local, err := resolveExplicit("v0.1.0", p, true, opts)
	if local {
		t.Fatal("a release-version match without tag/commit evidence accepted the compiler")
	}
	if err == nil {
		t.Fatal("offline explicit tag should report missing compiler when not installed")
	}
}
