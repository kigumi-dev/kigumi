package build_test

import (
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/cli/clitest"
	"kigumi/internal/toolchain/module"
)

func TestBuildWithLocalReplaceKeepsTransitiveResolutions(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	depRepo := filepath.Join(root, "dep")
	styleRepo := filepath.Join(root, "style")
	for _, dir := range []string{depRepo, styleRepo} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(dir, date string) string {
		t.Helper()
		t.Setenv("GIT_AUTHOR_DATE", date)
		t.Setenv("GIT_COMMITTER_DATE", date)
		clitest.Git(t, dir, "add", ".")
		clitest.Git(t, dir, "commit", "-q", "-m", date)
		return clitest.Git(t, dir, "rev-parse", "HEAD")
	}
	if err := os.WriteFile(filepath.Join(depRepo, "mod.kg"), clitest.Manifest("example.com/dep", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depRepo, "dep.kg"), []byte("pub fn value() -> Int {\n    1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clitest.Git(t, depRepo, "init", "-q")
	h0 := commit(depRepo, "2026-12-01T00:00:00Z")
	if err := os.WriteFile(filepath.Join(depRepo, "dep.kg"), []byte("pub fn value() -> Int {\n    2\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h1 := commit(depRepo, "2026-12-01T00:01:00Z")

	styleManifest := clitest.Manifest("example.com/style", "Require {\n    name: \"example.com/dep\"\n    version: \""+module.TagCommit(h0)+"\"\n    url: \"file://"+filepath.ToSlash(depRepo)+"\"\n}\n")
	if err := os.WriteFile(filepath.Join(styleRepo, "mod.kg"), styleManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(styleRepo, "style.kg"), []byte("pub fn value() -> Int {\n    3\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clitest.Git(t, styleRepo, "init", "-q")
	hStyle := commit(styleRepo, "2026-12-01T00:02:00Z")

	localDep := filepath.Join(root, "localdep")
	localStyle := filepath.Join(root, "localstyle")
	for _, dir := range []string{localDep, localStyle} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(localDep, "mod.kg"), clitest.Manifest("example.com/dep", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDep, "dep.kg"), []byte("pub fn value() -> Int {\n    4\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localStyle, "mod.kg"), clitest.Manifest("example.com/style", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localStyle, "style.kg"), []byte("pub fn value() -> Int {\n    5\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := filepath.Join(root, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	appManifest := clitest.Manifest("example.com/app",
		"Require {\n    name: \"example.com/dep\"\n    version: \""+module.TagCommit(h1)+"\"\n    url: \"file://"+filepath.ToSlash(depRepo)+"\"\n}\n"+
			"Require {\n    name: \"example.com/style\"\n    version: \""+module.TagCommit(hStyle)+"\"\n    url: \"file://"+filepath.ToSlash(styleRepo)+"\"\n}\n")
	if err := os.WriteFile(filepath.Join(app, "mod.kg"), appManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "main.kg"), []byte("import dep from example.com/dep\nimport style from example.com/style\nprint(\"${dep.value() + style.value()}\")\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := clitest.Execute(t, "--no-local", "get", app); code != 0 {
		t.Fatalf("get --no-local: exit %d\n%s%s", code, out, errOut)
	}
	before, err := os.ReadFile(filepath.Join(app, module.LockName))
	if err != nil {
		t.Fatal(err)
	}
	state, err := module.ReadLockState(app, module.LockKindModule)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{module.TagCommit(h0): false, module.TagCommit(h1): false}
	for _, res := range state.Resolutions {
		if _, ok := want[res.Requested]; ok {
			want[res.Requested] = true
		}
	}
	for requested, found := range want {
		if !found {
			t.Fatalf("setup lock lacks resolution %s: %+v", requested, state.Resolutions)
		}
	}
	local := "Replace {\n    name: \"example.com/dep\"\n    path: \"../localdep\"\n}\nReplace {\n    name: \"example.com/style\"\n    path: \"../localstyle\"\n}\n"
	if err := os.WriteFile(filepath.Join(app, module.LocalName), []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	std, _ := filepath.Abs("../../../../std")
	if code, out, errOut := clitest.Execute(t, "--std", std, "build", "--emit-llvm", app); code != 0 {
		t.Fatalf("build with local replace: exit %d\n%s%s", code, out, errOut)
	}
	afterLocal, err := os.ReadFile(filepath.Join(app, module.LockName))
	if err != nil {
		t.Fatal(err)
	}
	if string(afterLocal) != string(before) {
		t.Fatalf("local build changed the lock:\nbefore:\n%s\nafter:\n%s", before, afterLocal)
	}
	localStyleOnly := "Replace {\n    name: \"example.com/style\"\n    path: \"../localstyle\"\n}\n"
	if err := os.WriteFile(filepath.Join(app, module.LocalName), []byte(localStyleOnly), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := clitest.Execute(t, "--std", std, "build", "--emit-llvm", app); code != 0 {
		t.Fatalf("build with retained source: exit %d\n%s%s", code, out, errOut)
	}
	afterRetained, err := os.ReadFile(filepath.Join(app, module.LockName))
	if err != nil {
		t.Fatal(err)
	}
	if string(afterRetained) != string(before) {
		t.Fatalf("retained-source build changed the lock:\nbefore:\n%s\nafter:\n%s", before, afterRetained)
	}
	if code, out, errOut := clitest.Execute(t, "--std", std, "--no-local", "build", "--emit-llvm", app); code != 0 {
		t.Fatalf("build --no-local after local build: exit %d\n%s%s", code, out, errOut)
	}
	afterNoLocal, err := os.ReadFile(filepath.Join(app, module.LockName))
	if err != nil {
		t.Fatal(err)
	}
	if string(afterNoLocal) != string(before) {
		t.Fatalf("no-local build changed the lock:\nbefore:\n%s\nafter:\n%s", before, afterNoLocal)
	}
}
