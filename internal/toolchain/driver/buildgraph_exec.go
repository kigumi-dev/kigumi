package driver

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/artifact"
	"kigumi/internal/toolchain/buildgraph"
	"kigumi/internal/toolchain/module"
)

// ExecOptions is what the CLI resolved for one build: secret files by
// declared name and the extra C flags for the artifacts.
type ExecOptions struct {
	Secrets map[string]string
	CFlags  []string
	// ToolEnv is shared by every tool; ToolEnvSource is filtered by its declared names.
	ToolEnv       []string
	ToolEnvSource []string
	// Reproducible builds every artifact with BuildOptions.Reproducible,
	// for the --reproducible flag.
	Reproducible bool
	CacheTools   bool
	// Env is the allowlisted compiler environment (shared.CCEnv) each
	// artifact's Reproducible build runs its two internal builds in.
	Env     []string
	Link    LinkMode
	SizeMin bool
	// Reports, when set, receives each artifact's BuildReport by artifact name.
	Reports  map[string]BuildReport
	Progress func(BuildStage)
}

func ExecuteGraph(p *BuildProgram, rg *ResolvedGraph, outDir string, opts ExecOptions, stderr io.Writer) error {
	outDir, err := p.Module.compiler.Abs(outDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	root, _ := p.Module.compiler.Abs(p.Module.Root)
	roots, err := p.Roots(outDir)
	if err != nil {
		return err
	}
	g := rg.Graph
	reportBuildStage(opts.Progress, StageBuilding)
	var cache *actionCache
	if opts.CacheTools {
		cache = newActionCache(filepath.Join(outDir, actionCacheDirName))
		cache.resolution = p.Module.resolutionIdentity()
	}
	for _, f := range g.Files {
		// Re-check literal files at execution: the tree may have changed
		// since configure ran, and a symlink must not lead outside.
		if f.Kind == "literal" && !withinSandbox(roots, filepath.Join(root, filepath.FromSlash(f.Path))) {
			return fmt.Errorf("file %s is outside the module, its dependencies and the build output directory", f.Path)
		}
	}
	foldCase := pathCaseInsensitive(root) || pathCaseInsensitive(outDir)
	keyPath := func(path string) string { return buildPathKey(path, foldCase) }
	protected := buildProtectedPaths(root, g, keyPath)
	filePath := graphFilePath(root, outDir, g)
	canonicalOutDir := keyPath(outDir)
	checkOutput := func(what, path string) error {
		if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink; refusing to write through it", what)
		}
		clean := keyPath(path)
		rel, err := filepath.Rel(canonicalOutDir, clean)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("%s writes outside the output directory", what)
		}
		if owner, ok := protected[clean]; ok {
			return fmt.Errorf("%s would overwrite %s", what, owner)
		}
		for _, f := range g.Files {
			if f.Kind == "literal" && keyPath(filepath.Join(root, filepath.FromSlash(f.Path))) == clean {
				return fmt.Errorf("%s would overwrite input file %s", what, f.Path)
			}
		}
		return nil
	}
	for _, f := range g.Files {
		switch f.Kind {
		case "generated", "toolOutput":
			if err := checkOutput("build output "+f.Path, filepath.Join(outDir, f.Path)); err != nil {
				return err
			}
		}
	}
	for _, a := range g.Artifacts {
		for _, name := range buildgraph.ArtifactOutputNames(a) {
			if err := checkOutput("artifact "+a.Name, filepath.Join(outDir, name)); err != nil {
				return err
			}
		}
	}
	for _, f := range g.Files {
		if f.Kind == "generated" {
			if err := artifact.WriteOutput(filePath(f.ID), []byte(f.Content), 0o644); err != nil {
				return err
			}
		}
	}
	for _, node := range rg.Order {
		var idx int
		fmt.Sscanf(node[1:], "%d", &idx)
		if node[0] == 't' {
			if err := runToolStep(rg, idx, filePath, opts, outDir, cache, stderr); err != nil {
				return err
			}
			continue
		}
		if err := buildArtifact(p, rg, idx, filePath, outDir, opts, stderr); err != nil {
			return err
		}
	}
	return nil
}

func buildProtectedPaths(root string, g *buildgraph.Graph, keyPath func(string) string) map[string]string {
	out := map[string]string{}
	add := func(path, what string) {
		out[keyPath(path)] = what
	}
	for _, name := range []string{module.ManifestName, module.LocalName, module.FrameworkFileName, BuildFileName, "mod.lock.kg", ".kigumi-toolchain-build.json"} {
		add(filepath.Join(root, name), "module file "+name)
	}
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() {
				continue
			}
			if strings.HasSuffix(name, ".kg") || strings.HasPrefix(name, ".kigumi-") {
				add(filepath.Join(root, name), "module file "+name)
			}
		}
	}
	for _, f := range g.Files {
		if f.Kind == "literal" {
			add(filepath.Join(root, filepath.FromSlash(f.Path)), "input file "+f.Path)
		}
	}
	return out
}

// buildPathKey resolves symlinks on the longest existing prefix so aliases to one
// file share a key; case-insensitive filesystems fold the remainder to lowercase.
func buildPathKey(path string, foldCase bool) string {
	key := resolveExisting(filepath.Clean(path))
	if foldCase {
		key = strings.ToLower(key)
	}
	return key
}

// pathCaseInsensitive probes an existing path component for a case alias, so a
// case-sensitive host may still keep MOD.KG distinct from mod.kg.
func pathCaseInsensitive(path string) bool {
	resolved := resolveExisting(filepath.Clean(path))
	for {
		base := filepath.Base(resolved)
		alt := flipASCIICase(base)
		if alt != base {
			info, err := os.Stat(resolved)
			if err == nil {
				other, altErr := os.Stat(filepath.Join(filepath.Dir(resolved), alt))
				if altErr == nil {
					return os.SameFile(info, other)
				}
			}
		}
		parent := filepath.Dir(resolved)
		if parent == resolved {
			return false
		}
		resolved = parent
	}
}

func flipASCIICase(s string) string {
	b := []byte(s)
	changed := false
	for i, c := range b {
		switch {
		case 'a' <= c && c <= 'z':
			b[i], changed = c-'a'+'A', true
		case 'A' <= c && c <= 'Z':
			b[i], changed = c-'A'+'a', true
		}
	}
	if !changed {
		return s
	}
	return string(b)
}

// runToolStep runs one registered tool or earlier-built artifact with $in/$out/$secret filled in; a secret is copied to a private file for the run and removed afterward.
func runToolStep(rg *ResolvedGraph, idx int, filePath func(int) string, opts ExecOptions, outDir string, cache *actionCache, stderr io.Writer) error {
	secrets := opts.Secrets
	s := rg.Graph.ToolSteps[idx]
	name := s.Tool
	var program string
	var prefix, extraEnv []string
	if s.Kind == "artifact" {
		art := rg.Graph.Artifacts[s.Artifact]
		name, program = art.Name, artifactOut(outDir, art)
		extraEnv = declaredToolEnv(opts.ToolEnvSource, s.EnvNames)
	} else {
		tp, _ := rg.Frameworks[s.Framework].program(s.Tool)
		program, prefix = tp.Path, tp.Args
		extraEnv = append(declaredToolEnv(opts.ToolEnvSource, tp.EnvNames), tp.Env...)
	}
	var secretFiles []string
	defer func() {
		for _, f := range secretFiles {
			wipeAndRemove(f)
		}
	}()
	args := make([]string, 0, len(s.Args))
	display := make([]string, 0, len(s.Args))
	for _, a := range s.Args {
		if a != "" && (strings.Contains(a[1:], "$in:") || strings.Contains(a[1:], "$out:") || strings.Contains(a[1:], "$secret:")) {
			return fmt.Errorf("tool %s: a placeholder must be a whole argument, not part of %q", name, a)
		}
		d := a
		switch {
		case strings.HasPrefix(a, "$in:"):
			i, err := placeholderIndex(a, len(s.Inputs))
			if err != nil {
				return fmt.Errorf("tool %s: %w", name, err)
			}
			a = filePath(s.Inputs[i])
			d = a
		case strings.HasPrefix(a, "$out:"):
			i, err := placeholderIndex(a, len(s.Outputs))
			if err != nil {
				return fmt.Errorf("tool %s: %w", name, err)
			}
			a = filePath(s.Outputs[i])
			d = a
		case strings.HasPrefix(a, "$secret:"):
			i, err := placeholderIndex(a, len(s.Secrets))
			if err != nil {
				return fmt.Errorf("tool %s: %w", name, err)
			}
			secretName := rg.Graph.Secrets[s.Secrets[i]].Name
			src, ok := secrets[secretName]
			if !ok {
				return fmt.Errorf("tool %s needs secret %s; give --secret %s=<file> or KIGUMI_SECRET_%s", name, secretName, secretName, secretName)
			}
			data, err := os.ReadFile(src)
			if err != nil {
				return fmt.Errorf("secret %s: %w", secretName, err)
			}
			tmp, err := os.CreateTemp("", "kigumi-secret-")
			if err != nil {
				zeroBytes(data)
				return err
			}
			if _, err := tmp.Write(data); err != nil {
				zeroBytes(data)
				tmp.Close()
				wipeAndRemove(tmp.Name())
				return fmt.Errorf("secret %s: %w", secretName, err)
			}
			zeroBytes(data)
			if err := tmp.Close(); err != nil {
				wipeAndRemove(tmp.Name())
				return fmt.Errorf("secret %s: %w", secretName, err)
			}
			secretFiles = append(secretFiles, tmp.Name())
			a = tmp.Name()
			d = "$secret:" + secretName
		}
		args = append(args, a)
		display = append(display, d)
	}
	outPaths := make([]string, len(s.Outputs))
	outNames := make([]string, len(s.Outputs))
	for i, o := range s.Outputs {
		p := filePath(o)
		if err := artifact.CheckOutputSlot(p); err != nil {
			return fmt.Errorf("tool %s: %w", name, err)
		}
		outPaths[i] = p
		outNames[i] = rg.Graph.Files[o].Path
	}
	// The child environment is canonicalized once: the action key hashes
	// exactly what the process sees, so a reordered allowlist cannot split it.
	// A bare tool name is resolved through the compiler options' search path,
	// never the driver's own environment, and the resolved path is what both
	// the action key digests and the launch runs.
	program, resolvable := resolveProgram(rg.options, program)
	env := artifact.CanonicalEnv(append(toolEnv(opts.ToolEnv, rg.Graph.Request.Target), extraEnv...))
	fullArgs := append(append([]string{}, prefix...), args...)
	fullDisplay := append(append([]string{}, prefix...), display...)
	keyArgs := append(append([]string{}, prefix...), args...)
	// A step that takes a secret is never cached: the secret's bytes are not
	// part of the key, and hashing them would record a fingerprint of it.
	cacheable := cache != nil && resolvable && len(s.Secrets) == 0
	var action artifact.Action
	if cacheable {
		action, cacheable = toolAction(cache, rg, s, program, keyArgs, env, filePath, outNames)
	}
	if cacheable {
		key := action.Key()
		if cache.lookup(key, outPaths) {
			cache.stats.Hits++
			if diag.PrettyFor(stderr) {
				fmt.Fprintf(stderr, "%s %s build: tool %s reuses cached outputs (action %s)\n", diag.Cyan("│"), diag.IconReuse, diag.Green(name), diag.Dim("("+string(artifact.ShortHash(key))+")"))
			} else {
				fmt.Fprintf(stderr, "build: tool %s reuses cached outputs (action %s)\n", name, artifact.ShortHash(key))
			}
			return nil
		}
		cache.stats.Misses++
	} else if cache != nil {
		cache.stats.Uncacheable++
	}
	quarantined, err := artifact.Quarantine(outPaths)
	if err != nil {
		return fmt.Errorf("tool %s: quarantine a stale output: %w", name, err)
	}
	if diag.PrettyFor(stderr) {
		fmt.Fprintf(stderr, "%s %s build: tool %s runs trusted (no sandbox), env %s\n", diag.Cyan("│"), diag.IconBuild, diag.Bold(name), diag.Dim(envNames(env)))
	} else {
		fmt.Fprintf(stderr, "build: tool %s runs trusted (no sandbox), env %s\n", name, envNames(env))
	}
	var runErr error
	for attempt := 0; attempt < 100; attempt++ {
		cmd := exec.Command(program, fullArgs...)
		cmd.Dir = outDir
		cmd.Env = env
		cmd.Stderr = stderr
		cmd.Stdout = stderr
		runErr = cmd.Run()
		if runErr == nil || !errors.Is(runErr, syscall.ETXTBSY) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if runErr != nil {
		if restoreErr := artifact.RestoreQuarantined(outPaths, quarantined); restoreErr != nil {
			return errors.Join(fmt.Errorf("tool %s (%s %s) failed: %w", name, program, strings.Join(fullDisplay, " "), runErr), restoreErr)
		}
		return fmt.Errorf("tool %s (%s %s) failed: %w", name, program, strings.Join(fullDisplay, " "), runErr)
	}
	for _, o := range s.Outputs {
		p := filePath(o)
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() {
			if restoreErr := artifact.RestoreQuarantined(outPaths, quarantined); restoreErr != nil {
				return errors.Join(fmt.Errorf("tool %s did not produce a regular file at %s", name, rg.Graph.Files[o].Path), restoreErr)
			}
			return fmt.Errorf("tool %s did not produce a regular file at %s", name, rg.Graph.Files[o].Path)
		}
	}
	artifact.DropQuarantined(quarantined)
	if cacheable {
		if err := cache.store(action.Key(), outPaths, outNames); err != nil {
			if diag.PrettyFor(stderr) {
				fmt.Fprintf(stderr, "%s %s note: tool %s: its action was not recorded for reuse: %v\n", diag.Cyan("│"), diag.IconNote, diag.Bold(name), err)
			} else {
				fmt.Fprintf(stderr, "note: tool %s: its action was not recorded for reuse: %v\n", name, err)
			}
		} else {
			cache.stats.Stores++
		}
	}
	return nil
}
