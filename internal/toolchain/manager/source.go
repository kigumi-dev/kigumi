package manager

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/sri"
)

const maxSourceRecipeBytes = 64 << 10

type sourceRecipe struct {
	FormatVersion int                `json:"formatVersion"`
	Tools         []string           `json:"tools"`
	Steps         []sourceRecipeStep `json:"steps"`
}

type sourceRecipeStep struct {
	Tool string            `json:"tool"`
	Args []string          `json:"args"`
	Cwd  string            `json:"cwd,omitempty"`
	Env  map[string]string `json:"env,omitempty"`
}

var (
	recipeToolPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	recipeEnvPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	recipeVarPattern  = regexp.MustCompile(`\$\{([^}]*)\}`)
	recipeProtected   = map[string]bool{
		"GOTOOLCHAIN": true, "GOCACHE": true, "GOMODCACHE": true, "GOPATH": true,
		"GOTMPDIR": true, "GOWORK": true, "GOENV": true, "GOFLAGS": true,
		"GOOS": true, "GOARCH": true, "PATH": true,
	}
)

func recipeVars(source, work, cache, output string) map[string]string {
	return map[string]string{
		"source": source,
		"work":   work,
		"cache":  cache,
		"output": output,
		"os":     runtime.GOOS,
		"arch":   runtime.GOARCH,
	}
}

func readSourceRecipe(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSourceRecipeBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSourceRecipeBytes {
		return nil, fmt.Errorf("%s exceeds %d bytes", filepath.Base(path), maxSourceRecipeBytes)
	}
	return data, nil
}

func parseRecipe(data []byte) (sourceRecipe, error) {
	var r sourceRecipe
	if err := json.Unmarshal(data, &r); err != nil {
		return sourceRecipe{}, err
	}
	if r.FormatVersion != 1 {
		return sourceRecipe{}, fmt.Errorf("unsupported source recipe format %d", r.FormatVersion)
	}
	if len(r.Tools) == 0 || len(r.Tools) > 16 {
		return sourceRecipe{}, fmt.Errorf("source recipe requires 1..16 tools")
	}
	tools := map[string]bool{}
	for _, tool := range r.Tools {
		if !recipeToolPattern.MatchString(tool) || tools[tool] {
			return sourceRecipe{}, fmt.Errorf("invalid or duplicate source recipe tool %q", tool)
		}
		tools[tool] = true
	}
	if len(r.Steps) == 0 || len(r.Steps) > 32 {
		return sourceRecipe{}, fmt.Errorf("source recipe requires 1..32 steps")
	}
	allowedVars := recipeVars("s", "w", "c", "o")
	checkTemplate := func(value string) error {
		if strings.IndexByte(value, 0) >= 0 {
			return fmt.Errorf("source recipe contains a NUL byte")
		}
		for _, m := range recipeVarPattern.FindAllStringSubmatch(value, -1) {
			if _, ok := allowedVars[m[1]]; !ok {
				return fmt.Errorf("source recipe uses unknown variable %q", m[0])
			}
		}
		return nil
	}
	for _, step := range r.Steps {
		if !tools[step.Tool] {
			return sourceRecipe{}, fmt.Errorf("source recipe step uses unlisted tool %q", step.Tool)
		}
		if len(step.Args) > 256 {
			return sourceRecipe{}, fmt.Errorf("source recipe step has too many arguments")
		}
		for _, arg := range step.Args {
			if err := checkTemplate(arg); err != nil {
				return sourceRecipe{}, err
			}
		}
		if step.Cwd != "" {
			if err := checkTemplate(step.Cwd); err != nil {
				return sourceRecipe{}, err
			}
		}
		for name, value := range step.Env {
			if !recipeEnvPattern.MatchString(name) || recipeProtected[strings.ToUpper(name)] {
				return sourceRecipe{}, fmt.Errorf("source recipe environment variable %q is reserved or invalid", name)
			}
			if err := checkTemplate(value); err != nil {
				return sourceRecipe{}, err
			}
		}
	}
	return r, nil
}

func expandRecipe(value string, vars map[string]string) string {
	return recipeVarPattern.ReplaceAllStringFunc(value, func(token string) string {
		m := recipeVarPattern.FindStringSubmatch(token)
		if len(m) == 2 {
			if v, ok := vars[m[1]]; ok {
				return v
			}
		}
		return token
	})
}

func buildFromSource(opts Options, root string, ref buildRef) error {
	if ref.SourceRepo == "" {
		return fmt.Errorf("kigumi %s has no prebuilt archive and no source repository", ref.Commit)
	}
	if err := validateSourceRepo(opts, ref.SourceRepo); err != nil {
		return err
	}
	git, err := opts.lookPath("git")
	if err != nil {
		return fmt.Errorf("source build requires git: %w", err)
	}
	commitHex, err := sri.CommitHex(ref.Commit)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".staging-")
	if err != nil {
		return fmt.Errorf("create source build staging directory: %w", err)
	}
	defer os.RemoveAll(stage)
	source := filepath.Join(stage, "source")
	work := filepath.Join(stage, "work")
	cache := filepath.Join(root, ".cache")
	outputDir := filepath.Join(stage, "output")
	for _, dir := range []string{work, cache, outputDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := runGit(opts, context.Background(), git, "", "clone", "--quiet", "--no-checkout", ref.SourceRepo, source); err != nil {
		return err
	}
	if err := runGit(opts, context.Background(), git, source, "checkout", "--quiet", "--detach", commitHex); err != nil {
		return err
	}
	head, err := gitOutput(opts, context.Background(), git, source, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if strings.TrimSpace(head) != commitHex {
		return fmt.Errorf("source checkout HEAD %s does not match commit %s", strings.TrimSpace(head), ref.Commit)
	}
	status, err := gitOutput(opts, context.Background(), git, source, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status) != "" {
		return fmt.Errorf("source checkout is dirty after checking out %s", ref.Commit)
	}
	recipePath := filepath.Join(source, ".kigumi-toolchain-build.json")
	if _, err := gitOutput(opts, context.Background(), git, source, "ls-files", "--error-unmatch", "--", ".kigumi-toolchain-build.json"); err != nil {
		return fmt.Errorf("source commit %s has no tracked .kigumi-toolchain-build.json", ref.Commit)
	}
	recipeData, err := readSourceRecipe(recipePath)
	if err != nil {
		return fmt.Errorf("source recipe: %w", err)
	}
	recipe, err := parseRecipe(recipeData)
	if err != nil {
		return fmt.Errorf("source recipe: %w", err)
	}
	toolPaths := map[string]string{}
	for _, tool := range recipe.Tools {
		p, err := opts.lookPath(tool)
		if err != nil {
			return fmt.Errorf("source build requires %s on PATH: %w", tool, err)
		}
		toolPaths[tool] = p
	}
	binaryName := "kigumi"
	if runtime.GOOS == "windows" {
		binaryName = "kigumi.exe"
	}
	outputPath := filepath.Join(outputDir, binaryName)
	vars := recipeVars(source, work, cache, outputPath)
	baseEnv := withEnv(sourceEnv(opts), map[string]string{
		"GOTOOLCHAIN": "local",
		"GOCACHE":     filepath.Join(cache, "go-build"),
		"GOMODCACHE":  filepath.Join(cache, "go-mod"),
		"GOPATH":      filepath.Join(cache, "go"),
		"GOTMPDIR":    work,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	for i, step := range recipe.Steps {
		args := make([]string, len(step.Args))
		for j, arg := range step.Args {
			args[j] = expandRecipe(arg, vars)
		}
		dir := source
		if step.Cwd != "" {
			expanded := expandRecipe(step.Cwd, vars)
			if filepath.IsAbs(expanded) {
				dir = filepath.Clean(expanded)
			} else {
				dir = filepath.Join(source, expanded)
			}
		}
		if !pathInsideAny(opts, dir, source, work, outputDir, cache) {
			return fmt.Errorf("source recipe step %d cwd %q escapes the build directory", i, dir)
		}
		overrides := map[string]string{}
		for name, value := range step.Env {
			overrides[name] = expandRecipe(value, vars)
		}
		cmd := exec.CommandContext(ctx, toolPaths[step.Tool], args...)
		cmd.Dir = dir
		cmd.Env = withEnv(baseEnv, overrides)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("source recipe step %d (%s) failed: %w", i, step.Tool, err)
		}
	}
	st, err := os.Stat(outputPath)
	if err != nil || st.IsDir() {
		return fmt.Errorf("source recipe did not produce %s", outputPath)
	}
	if err := os.Chmod(outputPath, 0o755); err != nil && runtime.GOOS != "windows" {
		return err
	}
	manifest := toolchainManifest{Commit: ref.Commit, CommitTime: ref.CommitTime, Compat: ref.Compat, Tag: ref.Tag}
	if err := verifyBinaryIdentity(opts, outputPath, manifest); err != nil {
		return err
	}
	binData, err := os.ReadFile(outputPath)
	if err != nil {
		return err
	}
	tree, err := module.TreeHash(outputDir)
	if err != nil {
		return err
	}
	meta := storedArtifact{
		FormatVersion: 1,
		Commit:        ref.Commit,
		CommitTime:    ref.CommitTime,
		Compat:        ref.Compat,
		Tag:           ref.Tag,
		SourceRepo:    ref.SourceRepo,
		Binary:        binaryName,
		BinarySHA256:  sri.SHA256Digest(binData),
		TreeSHA256:    tree,
		InstalledAt:   time.Now().UTC(),
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outputDir, "metadata.json"), data, 0o644); err != nil {
		return err
	}
	finalDir, err := artifactDir(root, ref.Commit)
	if err != nil {
		return err
	}
	if _, err := os.Stat(finalDir); err == nil {
		return nil
	}
	if err := os.Rename(outputDir, finalDir); err != nil {
		if _, statErr := os.Stat(finalDir); statErr == nil {
			return nil
		}
		return fmt.Errorf("commit source build: %w", err)
	}
	return nil
}

func validateSourceRepo(opts Options, raw string) error {
	if err := validateURL(raw); err == nil {
		return nil
	} else if strings.HasPrefix(raw, "file://") && opts.getenv("KIGUMI_TOOLCHAIN_ALLOW_LOCAL_SOURCE") == "1" {
		return nil
	} else {
		return err
	}
}

func pathInsideAny(opts Options, path string, roots ...string) bool {
	abs, err := opts.abs(path)
	if err != nil {
		return false
	}
	for _, root := range roots {
		r, err := opts.abs(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(r, abs)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func sourceEnvAllowed(name string) bool {
	upper := strings.ToUpper(name)
	switch upper {
	case "PATH", "LANG", "LANGUAGE", "TMPDIR", "TEMP", "TMP", "TEMPDIR",
		"HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH",
		"SYSTEMROOT", "WINDIR", "GOROOT":
		return true
	}
	return strings.HasPrefix(upper, "LC_")
}

// sourceEnv returns the process environment entries a pinned source recipe or
// git subprocess may see: paths, locale, temp and home only.
func sourceEnv(opts Options) []string {
	values := map[string]string{}
	var order []string
	for _, entry := range opts.Env {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || !sourceEnvAllowed(name) {
			continue
		}
		key := strings.ToUpper(name)
		if _, seen := values[key]; !seen {
			order = append(order, key)
		}
		values[key] = value
	}
	out := make([]string, 0, len(order))
	for _, key := range order {
		out = append(out, key+"="+values[key])
	}
	return out
}

func withEnv(base []string, overrides map[string]string) []string {
	pending := make(map[string]string, len(overrides))
	names := make([]string, 0, len(overrides))
	for name, value := range overrides {
		pending[strings.ToUpper(name)] = value
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]string, 0, len(base)+len(overrides))
	seen := make(map[string]bool, len(base)+len(overrides))
	for _, entry := range base {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		key := strings.ToUpper(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		if override, ok := pending[key]; ok {
			out = append(out, name+"="+override)
		} else {
			out = append(out, name+"="+value)
		}
	}
	for _, name := range names {
		key := strings.ToUpper(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name+"="+overrides[name])
	}
	return out
}

func gitEnv(opts Options) []string {
	return withEnv(sourceEnv(opts), map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_TERMINAL_PROMPT": "0",
	})
}

func runGit(opts Options, ctx context.Context, git, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, git, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = gitEnv(opts)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func gitOutput(opts Options, ctx context.Context, git, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, git, args...)
	cmd.Dir = dir
	cmd.Env = gitEnv(opts)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}
