// Package module reads and edits manifests, lock files and local overrides, selects dependency versions and locates the fetched-module cache.
package module

import (
	"fmt"
	"path/filepath"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/isr"
	"kigumi/internal/lang/token"
)

// ManifestName is the manifest that marks a module root. It is written in
// Kigumi record-literal syntax, one record per statement:
//
//	Module { name: "app" }
//
//	Require {
//	    name: "greet"
//	    version: "v0.1.0"        // exact tag, commit, or a semver range such as "^1.2"
//	    url: "https://example.com/greet.git"
//	    alias: "greet1"   // optional import prefix; lets two versions coexist
//	}
//	Replace {
//	    name: "greet"
//	    path: "../greet"
//	}
//
// `zig` (on Module, or a standalone `Zig { version: "..." }` record) pins the exact zig version a native build or Header import must resolve.
const ManifestName = "mod.kg"

// LockName records what each Require resolved to.
const LockName = "mod.lock.kg"

// FrameworkFileName describes a Framework: its name, version and the
// external tools a build program may run through it.
const FrameworkFileName = "kigumi.framework.kg"

const WorkspaceFileName = "workspace.kg"

// IsManifest reports whether a file name is a manifest, a lock file
// (mod.lock.kg or a script's <file>.lock.kg) or the local override; none of
// them is a package file.
func IsManifest(name string) bool {
	return name == WorkspaceFileName || name == ManifestName || name == LocalName || name == FrameworkFileName || strings.HasSuffix(name, ".lock.kg")
}

type ModFile struct {
	Name string
	// Kigumi is the toolchain version the module was written for.
	Kigumi       string
	Requires     []Require
	RequireSpans []token.Span
	Links        []Link
	Native       []NativeOptions
	// Sources are candidate native sources (a file or a directory of
	// them), relative to the module directory; see Source.
	Sources []NativeSource
	// Headers are C headers to import as generated packages.
	Headers []HeaderImport
	// Zig is the version a native build or Header import must resolve ("" unpinned);
	// only the root module's pin is consulted, never a dependency's.
	Zig string
	// ZigSpan is where Zig was declared (the Module record's `zig` field,
	// or a standalone Zig record), for a build-time resolution diagnostic.
	ZigSpan  token.Span
	Embedder []string
	// Interrupt is the interrupt configuration of `Interrupt` records; the root module's is the limit, a dependency's only narrows its own handlers.
	Interrupt isr.Config
}

// NativeSource is a native file or directory, selected by language and platform suffix.
type NativeSource struct {
	Path       string `json:"path"`
	Package    string `json:"package,omitempty"`
	When       string `json:"when,omitempty"`
	Asm        bool   `json:"asm,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Compiler   string `json:"compiler,omitempty"`
	CXXStd     string `json:"cxx_std,omitempty"`
	CXXRuntime string `json:"cxx_runtime,omitempty"`
}

// Link is a C library (`-l`) or search path (`-L`) the module's extern
// blocks need; source files carry no link attributes.
type Link struct {
	Library, Search                   string
	Framework, FrameworkSearch, Rpath string
	Package, When                     string
}

type Require struct {
	Name, Version, URL string
	Revision           *ResolvedRevision
	// Alias is an optional import prefix that replaces Name as this
	// Require's effective key, so two versions of one module can coexist.
	Alias string
	// Range is set when Version is a semver range rather than an exact
	// revision. Resolution replaces Version with a concrete selected tag
	// while keeping Range for validation and diagnostics.
	Range *VersionRange
}

// IsRange reports whether the request still needs a concrete version. Range
// stays attached after WithVersion so Accepts can validate the lock, but a
// resolved request is no longer unresolved.
func (r Require) IsRange() bool { return r.Range != nil && ValidVersion(r.Version) != nil }

// WithVersion returns the request with a concrete selected version. A range
// stays attached so callers can check that a locked version still satisfies it.
func (r Require) WithVersion(version string) Require {
	r.Version = version
	return r
}

// Accepts reports whether version is the exact request or satisfies its range.
func (r Require) Accepts(version string) bool {
	if r.Range == nil {
		return version == r.Version
	}
	return r.Range.AcceptsString(version)
}

// Key is the effective import and selection prefix of a Require: its alias
// when it has one, else its real module name. Two Requires for the same real
// name with different aliases are independent dependencies.
func (r Require) Key() string {
	if r.Alias != "" {
		return r.Alias
	}
	return r.Name
}

// HeaderImport is a `Header { path, package }` record: a C header, relative
// to the module directory, imported as the package `c/<package>`
type HeaderImport struct {
	Path, Package         string
	When, Sysroot, Config string
	Include, Define       []string
}

var manifestFields = map[string][]string{
	"Module":    {"name", "kigumi", "zig"},
	"Require":   {"name", "version", "url", "alias"},
	"Replace":   {"name", "path"},
	"Link":      {"library", "search", "framework", "frameworkSearch", "rpath", "package", "when"},
	"Native":    {"package", "when", "sysroot", "config"},
	"Source":    {"c", "asm", "cxx", "objc", "objcxx", "package", "when", "compiler", "cxx_std", "cxx_runtime"},
	"Header":    {"path", "package", "when", "sysroot", "config"},
	"Zig":       {"version"},
	"Interrupt": {"handler", "allow"},
	"Embedder":  {"symbol"},
}

// ReadModFile parses root/mod.kg; ok is false when there is none.
func ReadModFile(root string) (ModFile, bool, error) {
	src, ok, err := readFileMaybe(filepath.Join(root, ManifestName))
	if err != nil {
		return ModFile{}, false, err
	}
	if !ok {
		return ModFile{}, false, nil
	}
	f := token.NewFile(ManifestName, src)
	mf, ds := ParseModFile(f)
	if len(ds) > 0 {
		return mf, true, fmt.Errorf("%s: %s", filepath.Join(root, ManifestName), diag.RenderAll(f, ds[:1]))
	}
	return mf, true, nil
}

// ParseModFile decodes a manifest; every problem becomes a diagnostic
// positioned in f so editors can show it.
func ParseModFile(f *token.File) (ModFile, []diag.Diagnostic) {
	recs, ds := ParseRecordsWithStringLists(f, manifestFields, manifestLists)
	mf, more := modFileOf(recs, true)
	return mf, append(ds, more...)
}
