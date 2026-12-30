package config

import (
	"errors"
	"path/filepath"
	"runtime"
)

// CompilerOptions holds process facts that reach the compiler; the compiler reads the process through none of them when one is zero.
type CompilerOptions struct {
	// Host is the OS and architecture the default target and a Link search use.
	Host Target
	// CacheDir is the per-user cache root.
	CacheDir string
	// Cwd is the directory a running program's relative paths resolve against.
	Cwd string
	// PathDirs is the tool search path (zig, clang, ld); nil and empty both find nothing.
	PathDirs []string
	// Home is the user's home directory, the base of the managed zig store.
	Home string
	// Sysroot is the mobile SDK sysroot (KIGUMI_SYSROOT: NDK or iPhoneOS / simulator SDK);
	// it is passed to the C compiler without walking or hashing the SDK tree.
	Sysroot string
	// CC is KIGUMI_CC: an explicit C compiler path (clang for sanitizer builds) used instead of the managed zig; never searched for.
	CC string
	// CCompilerArgv replaces the C compiler lookup in CCompiler when non-empty.
	CCompilerArgv []string
	// PrefixMaps rewrite the directory prefixes the C compiler embeds in its
	// output (debug info, __FILE__, string literals), so a reproducible build
	// names the same sources from any checkout, cache or cwd. When set, they
	// replace the default Cwd map, which would otherwise also rewrite system
	// headers under cwd. The last match wins, so a narrower directory must
	// follow a wider one.
	PrefixMaps []PrefixMap
}

// PrefixMap replaces Dir in an embedded path with Prefix.
type PrefixMap struct {
	Dir    string
	Prefix string
}

// HostTarget is the machine kigumi runs on, the fallback for CompilerOptions.Host
// and the one target minted without a triple: Triple stays empty as the host
// marker, while OS and Arch are the platform-file names. Any other target
// comes from TargetFromTriple.
func HostTarget() Target {
	return Target{OS: runtime.GOOS, Arch: runtime.GOARCH, Sys: "posix"}
}

func (o CompilerOptions) HostOrAmbient() Target {
	if o.Host.OS != "" {
		return o.Host
	}
	return HostTarget()
}

func (o CompilerOptions) CacheRoot() (string, error) {
	if o.CacheDir == "" {
		return "", errors.New("CompilerOptions.CacheDir is required to locate the cache")
	}
	return o.CacheDir, nil
}

// Abs resolves a relative p against the options' Cwd; an empty Cwd is an error.
func (o CompilerOptions) Abs(p string) (string, error) {
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	if o.Cwd == "" {
		return "", errors.New("CompilerOptions.Cwd is required to resolve " + p)
	}
	return filepath.Join(o.Cwd, p), nil
}
