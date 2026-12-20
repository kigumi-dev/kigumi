package manager

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kigumi/internal/toolchain/sri"
)

func testEnvMap(t *testing.T, env []string) map[string]string {
	t.Helper()
	out := make(map[string]string, len(env))
	for _, entry := range env {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			t.Fatalf("malformed environment entry %q", entry)
		}
		if _, duplicate := out[name]; duplicate {
			t.Fatalf("duplicate environment name %q", name)
		}
		out[name] = value
	}
	return out
}

func TestSourceEnvAllowlist(t *testing.T) {
	opts := Options{Env: []string{
		"PATH=/usr/bin:/bin",
		"HOME=/home/tester",
		"LANG=C.UTF-8",
		"LC_ALL=C",
		"LC_CTYPE=C",
		"TMPDIR=/tmp/tester",
		"TEMP=/tmp/tester",
		"TMP=/tmp/tester",
		"GOROOT=/opt/go",
		"SECRET_TOKEN=do-not-leak",
		"AWS_SECRET_ACCESS_KEY=secret",
		"GITHUB_TOKEN=ghp_secret",
		"GOPROXY=https://user:pass@example.com",
		"GOFLAGS=-mod=mod",
		"GIT_CONFIG_GLOBAL=/secret/gitconfig",
		"KIGUMI_TOOLCHAIN_ALLOW_LOCAL_SOURCE=1",
	}}
	env := testEnvMap(t, sourceEnv(opts))
	for name, want := range map[string]string{
		"PATH":   "/usr/bin:/bin",
		"HOME":   "/home/tester",
		"LANG":   "C.UTF-8",
		"LC_ALL": "C",
		"TMPDIR": "/tmp/tester",
		"GOROOT": "/opt/go",
	} {
		if got := env[name]; got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{
		"SECRET_TOKEN", "AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN", "GOPROXY",
		"GOFLAGS", "GIT_CONFIG_GLOBAL", "KIGUMI_TOOLCHAIN_ALLOW_LOCAL_SOURCE",
	} {
		if _, ok := env[name]; ok {
			t.Fatalf("%s leaked into the source recipe environment", name)
		}
	}

	overridden := testEnvMap(t, withEnv(sourceEnv(opts), map[string]string{
		"HOME":  "/override/home",
		"EXTRA": "recipe-value",
	}))
	if overridden["HOME"] != "/override/home" || overridden["EXTRA"] != "recipe-value" {
		t.Fatalf("overrides did not apply: %v", overridden)
	}
	if overridden["PATH"] != "/usr/bin:/bin" {
		t.Fatalf("base PATH lost: %v", overridden)
	}
}

func TestGitEnvAllowlist(t *testing.T) {
	opts := Options{Env: []string{
		"PATH=/usr/bin:/bin",
		"HOME=/home/tester",
		"TMPDIR=/tmp/tester",
		"SECRET_TOKEN=do-not-leak",
		"GITHUB_TOKEN=ghp_secret",
		"GOPROXY=https://user:pass@example.com",
		"GIT_CONFIG_GLOBAL=/secret/gitconfig",
		"GIT_CONFIG_COUNT=1",
	}}
	env := testEnvMap(t, gitEnv(opts))
	if env["PATH"] != "/usr/bin:/bin" || env["HOME"] != "/home/tester" || env["TMPDIR"] != "/tmp/tester" {
		t.Fatalf("allowed git environment missing: %v", env)
	}
	if env["GIT_CONFIG_GLOBAL"] != os.DevNull || env["GIT_CONFIG_NOSYSTEM"] != "1" || env["GIT_TERMINAL_PROMPT"] != "0" {
		t.Fatalf("git hardening environment missing: %v", env)
	}
	if env["GIT_CONFIG_COUNT"] != "" {
		t.Fatalf("arbitrary git config leaked: %v", env)
	}
	for _, name := range []string{"SECRET_TOKEN", "GITHUB_TOKEN", "GOPROXY"} {
		if _, ok := env[name]; ok {
			t.Fatalf("%s leaked into the git environment", name)
		}
	}
}

func TestReadSourceRecipeValidatesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".kigumi-toolchain-build.json")
	body := []byte(`{"formatVersion":1}`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readSourceRecipe(path)
	if err != nil || string(got) != string(body) {
		t.Fatalf("readSourceRecipe = %q, %v", got, err)
	}

	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "recipe-link")
		if err := os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		if _, err := readSourceRecipe(link); err == nil {
			t.Fatal("accepted a symlink source recipe")
		}
	}

	large := filepath.Join(dir, "large.json")
	if err := os.WriteFile(large, []byte(strings.Repeat("x", maxSourceRecipeBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readSourceRecipe(large); err == nil {
		t.Fatal("accepted an oversized source recipe")
	}
}

func TestSourceBuildUsesAllowlistedEnvAndLocalFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("source recipe uses a POSIX shell")
	}
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is unavailable")
	}
	repo := t.TempDir()
	recipe := `{"formatVersion":1,"tools":["probe"],"steps":[{"tool":"probe","args":["${output}"],"env":{"RECIPE_VALUE":"declared"}}]}`
	if err := os.WriteFile(filepath.Join(repo, ".kigumi-toolchain-build.json"), []byte(recipe), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "t"},
		{"add", "."},
		{"commit", "-qm", "source"},
	} {
		cmd := exec.Command(gitPath, args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	cmd := exec.Command(gitPath, "rev-parse", "HEAD")
	cmd.Dir = repo
	head, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	commit, err := sri.CommitFromHex(strings.TrimSpace(string(head)))
	if err != nil {
		t.Fatal(err)
	}

	probeDir := t.TempDir()
	probePath := filepath.Join(probeDir, "probe")
	probe := "#!/bin/sh\nset -eu\n" +
		`[ -n "${PATH:-}" ] || { echo "PATH missing" >&2; exit 41; }` + "\n" +
		`[ -n "${HOME:-}" ] || { echo "HOME missing" >&2; exit 42; }` + "\n" +
		`[ "${RECIPE_VALUE:-}" = declared ] || { echo "recipe override missing" >&2; exit 43; }` + "\n" +
		`[ -z "${SECRET_TOKEN:-}" ] || { echo "secret leaked" >&2; exit 44; }` + "\n" +
		`[ -z "${GITHUB_TOKEN:-}" ] || { echo "secret leaked" >&2; exit 45; }` + "\n" +
		`[ -z "${GOPROXY:-}" ] || { echo "goproxy leaked" >&2; exit 46; }` + "\n" +
		`[ -z "${GIT_CONFIG_GLOBAL:-}" ] || { echo "git env leaked" >&2; exit 47; }` + "\n" +
		"cat > \"$1\" <<'EOF'\n" +
		"#!/bin/sh\n" +
		"if [ \"$1\" = version ] && [ \"$2\" = --json ]; then\n" +
		"  printf '%s\\n' '{\"release\":\"9.0.0\",\"commit\":\"" + commit + "\",\"commitTime\":\"2026-12-20T00:00:00Z\",\"dirty\":false,\"compat\":\"9.0\"}'\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 0\n" +
		"EOF\n" +
		"chmod +x \"$1\"\n"
	if err := os.WriteFile(probePath, []byte(probe), 0o755); err != nil {
		t.Fatal(err)
	}

	home := t.TempDir()
	tmp := t.TempDir()
	root := t.TempDir()
	opts := Options{
		Cwd:  root,
		Home: home,
		Env: []string{
			"PATH=" + os.Getenv("PATH"),
			"HOME=" + home,
			"LANG=C",
			"TMPDIR=" + tmp,
			"SECRET_TOKEN=do-not-leak",
			"GITHUB_TOKEN=ghp_secret",
			"GOPROXY=https://user:pass@proxy.example",
			"GIT_CONFIG_GLOBAL=" + filepath.Join(probeDir, "gitconfig"),
			"KIGUMI_TOOLCHAIN_ALLOW_LOCAL_SOURCE=1",
		},
		LookPath: func(name string) (string, error) {
			switch name {
			case "git":
				return gitPath, nil
			case "probe":
				return probePath, nil
			default:
				return "", fmt.Errorf("unexpected tool %s", name)
			}
		},
	}
	ref := buildRef{
		Commit:         commit,
		CommitTime:     "2026-12-20T00:00:00Z",
		Compat:         "9.0",
		Tag:            "v9.0.0",
		SourceRepo:     "file://" + repo,
		ManifestURL:    "",
		ManifestSHA256: "",
	}
	if err := buildFromSource(opts, root, ref); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := readStored(root, commit); !ok {
		t.Fatal("source-built compiler was not stored")
	}
}
