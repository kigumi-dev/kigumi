// Package cheader imports a C header into Kigumi extern(C) declarations by
// running `zig translate-c` and reading its output, instead of embedding a C parser.
package cheader

import (
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/toolchain/zig"
)

// Options selects one header import.
type Options struct {
	// ZigPath is the zig binary to run (internal/toolchain/driver's own lookup).
	ZigPath string
	// Target is the compile triple translate-c should see, matching the
	// current build (internal/toolchain/config Target.CompileTriple()); "" for host.
	Target       string
	ABI          ABI
	CFlags       []string
	IncludeRoots []string
	// HeaderPath is the header's absolute path.
	HeaderPath string
	// CacheDir is the base directory Import keys entries under; the
	// driver points it at the module cache root it already uses.
	CacheDir string
	// Run overrides how translate-c is invoked; nil uses RunZig.
	Run Runner
	// DepRun overrides how the include closure is discovered; nil uses
	// RunZigDeps.
	DepRun     DepRunner
	Root       string
	UserDepRun DepRunner
	// Abs resolves a path against the working directory the paths zig reports are relative to.
	Abs func(string) (string, error)
}

// Result is one header's generated Kigumi source.
type Result struct {
	// Source is the generated package's file content.
	Source string
	// Skipped lists what the header declared that this importer left out,
	// one entry per declaration; nil when nothing was skipped.
	Skipped []string
	// FromCache is true when Source came from a prior run's cache entry
	// rather than a fresh zig translate-c invocation.
	FromCache bool
	// CachePath is the generated file's path on disk, so the driver loads it
	// like any other package file (real spans for diagnostics, hover and doc).
	CachePath string
	// Manifest is the published cache entry's full identity.
	Manifest Manifest
}

// translateArgv is the non-path flags RunZig passes to translate-c; part of
// the cache key, unlike HeaderPath (closureSources hashes its content instead).
func translateArgv(target string) []string {
	argv := []string{"translate-c", "-lc"}
	if target != "" {
		argv = append(argv, "-target", target)
	}
	return argv
}

// closureSources hashes headerPath and every file depRun reported. A file
// that cannot be read fails the import rather than producing a partial
// closure that would poison the cache key.
func closureSources(opts Options, deps []string) ([]SourceFile, error) {
	base := opts.Root
	if base == "" {
		base = filepath.Dir(opts.HeaderPath)
	}
	seen := map[string]bool{}
	var out []SourceFile
	add := func(path string, entry bool) error {
		if seen[path] {
			return nil
		}
		seen[path] = true
		sum, err := hashFile(path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", path, err)
		}
		out = append(out, SourceFile{Path: path, Rel: stableSourcePath(opts, base, path), Sha256: sum, Entry: entry})
		return nil
	}
	if err := add(opts.HeaderPath, true); err != nil {
		return nil, err
	}
	for _, d := range deps {
		if err := add(d, false); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func stableSourcePath(opts Options, base, path string) string {
	abs := func(p string) string {
		if opts.Abs != nil {
			if a, err := opts.Abs(p); err == nil {
				return filepath.Clean(a)
			}
		}
		if a, err := filepath.Abs(p); err == nil {
			return filepath.Clean(a)
		}
		return filepath.Clean(p)
	}
	rel, err := filepath.Rel(abs(base), abs(path))
	if err != nil {
		return filepath.ToSlash(filepath.Clean(path))
	}
	return filepath.ToSlash(rel)
}

// Import keys on opts.HeaderPath's full include closure and, on a miss,
// invokes zig translate-c and publishes a fresh cache entry.
func Import(opts Options) (Result, error) {
	opts.CFlags = normalizeFlags(opts.CFlags)
	run := opts.Run
	if run == nil {
		run = func(zigPath, target, headerPath string) ([]byte, error) {
			return runZigWithFlags(zigPath, target, headerPath, opts.CFlags)
		}
	}
	depRun := opts.DepRun
	if depRun == nil {
		depRun = func(zigPath, target, headerPath string) ([]string, error) {
			return runZigDepsWithFlags("-M", zigPath, target, headerPath, opts.CFlags)
		}
	}
	zigDigest, err := zig.Fingerprint(opts.ZigPath)
	if err != nil {
		return Result{}, err
	}
	deps, err := depRun(opts.ZigPath, opts.Target, opts.HeaderPath)
	if err != nil {
		return Result{}, fmt.Errorf("discovering %s's includes: %w", opts.HeaderPath, err)
	}
	if err := confineIncludes(opts); err != nil {
		return Result{}, err
	}
	closure, err := closureSources(opts, deps)
	if err != nil {
		return Result{}, err
	}
	argv := append(translateArgv(opts.Target), opts.CFlags...)
	dir := filepath.Join(opts.CacheDir, cacheKey(closure, zigDigest, argv, opts.ABI))
	genPath := filepath.Join(dir, "gen.kg")
	if mf, ok := readManifest(dir); ok {
		if src, err := os.ReadFile(genPath); err == nil {
			return Result{Source: string(src), Skipped: mf.Skipped, FromCache: true, CachePath: genPath, Manifest: mf}, nil
		}
	}
	full, baseline, err := translateBoth(run, opts.ZigPath, opts.Target, opts.HeaderPath, opts.ABI)
	if err != nil {
		return Result{}, fmt.Errorf("importing %s: %w", opts.HeaderPath, err)
	}
	source, skipped := GenerateWith(full, baseline, opts.ABI, wideStringMacros(closure))
	mf := Manifest{
		FormatVersion:     formatVersion,
		ZigDigest:         zigDigest,
		TranslatorVersion: zigVersionString(opts.ZigPath),
		Target:            opts.Target,
		ABI:               opts.ABI,
		Argv:              argv,
		Sources:           closure,
		Skipped:           skipped,
	}
	if err := os.MkdirAll(opts.CacheDir, 0o755); err != nil {
		return Result{}, err
	}
	if err := publishEntry(opts.CacheDir, dir, source, mf); err != nil {
		return Result{}, err
	}
	return Result{Source: source, Skipped: skipped, FromCache: false, CachePath: genPath, Manifest: mf}, nil
}
