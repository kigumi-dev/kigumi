// Package version holds the toolchain version that `kigumi --version`
// prints, plus the fuller build provenance `kigumi doctor` and JSON commands report.
package version

import (
	"runtime/debug"
	"time"

	"kigumi/internal/toolchain/sri"
	"kigumi/internal/toolchain/zig/store"
)

// Toolchain is the compatibility series compared with Toolchain.kigumi.version, separate from Release below.
const Toolchain = "0.1"

// Release is the human-facing release version.
const Release = "0.1.0"

// Zig is the version std and the examples are pinned to; ZIG_VERSION at the
// repository root mirrors it for CI, which has no Go toolchain built yet.
const Zig = store.DefaultVersion

// Format versions for machine-readable outputs: each bumps on its own when
// that output's meaning changes; adding a field never bumps it.
const (
	SchemaFormatVersion    = 1
	ModJSONFormatVersion   = 1
	BuildPlanFormatVersion = 1
	DoctorFormatVersion    = 1
	// CatalogFormatVersion wraps `kigumi doctor --catalog` and `kigumi schema --catalog`.
	CatalogFormatVersion = 1
	// ExpandFormatVersion wraps `kigumi expand --format json`; CHeaderFormatVersion
	// wraps `kigumi emit-c-header --format json`.
	ExpandFormatVersion  = 1
	CHeaderFormatVersion = 1
	// SchemaIRFormatMajor/Minor version internal/toolchain/contract/schema's envelope; a minor
	// bump only adds fields or node kinds an older reader can ignore.
	SchemaIRFormatMajor = 1
	SchemaIRFormatMinor = 8
)

// CanonicalABIVersion names the WASI release whose Canonical ABI the Schema
// IR's lowering follows (language spec §13.5); emit-schema reports it so a
// consumer never assumes a version from the schema alone.
const CanonicalABIVersion = "0.3"

// AbiRevision names the native Kigumi ABI generation this compiler emits
// (calling convention, layout, drop glue, ...); bump on any incompatible change, independent of Release.
const AbiRevision = 1

// Display is the one-line version `kigumi --version` prints: release, short
// commit when the build has VCS metadata, and a dirty marker.
func Display() string {
	p := Current()
	out := p.Release
	if p.Commit != "" && p.Commit != "unknown" {
		out += " " + shortCommit(p.Commit)
	}
	if p.Dirty {
		out += " dirty"
	}
	return out
}

func shortCommit(commit string) string {
	if hex, err := sri.CommitHex(commit); err == nil {
		commit = hex
	}
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

// Provenance identifies the exact build: commit, dirty working tree and Go
// toolchain, so CLI and LSP both report this instead of hard-coding a version string.
type Provenance struct {
	Release   string `json:"release"`
	Commit    string `json:"commit"`
	Dirty     bool   `json:"dirty"`
	GoVersion string `json:"goVersion"`
	// Compat and Tag stay out of envelopes that already carry the toolchain identity.
	CommitTime time.Time `json:"commitTime,omitzero"`
	Compat     string    `json:"-"`
	Tag        string    `json:"-"`
}

// Label is the build's name for humans and editors: <yyyy-mm-dd>-<12 hex>[-dirty],
// or the short commit alone when the build has no commit time.
func (p Provenance) Label() string {
	commit := p.Commit
	if commit == "" || commit == "unknown" {
		return "unknown"
	}
	short := shortCommit(commit)
	out := short
	if !p.CommitTime.IsZero() {
		out = p.CommitTime.UTC().Format("2006-01-02") + "-" + short
	}
	if p.Dirty {
		out += "-dirty"
	}
	return out
}

// Envelope is the common shape of a versioned JSON output: kind names the
// payload, and a consumer within one formatVersion ignores fields it does not know.
type Envelope struct {
	FormatVersion int        `json:"formatVersion"`
	Toolchain     Provenance `json:"toolchain"`
	Kind          string     `json:"kind"`
	Data          any        `json:"data"`
}

// Wrap builds an Envelope around data, stamped with the running build's
// provenance.
func Wrap(kind string, formatVersion int, data any) Envelope {
	return Envelope{FormatVersion: formatVersion, Toolchain: Current(), Kind: kind, Data: data}
}

// Current reads the running binary's embedded module and VCS info; fields
// Go could not determine stay at their zero value ("unknown" for Commit).
func Current() Provenance {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return fromBuildInfo(nil)
	}
	return fromBuildInfo(info)
}

// buildTag is stamped by release builds so a released binary carries its
// tag even when Go's main-module version is a devel pseudo-version.
var buildTag string

func fromBuildInfo(info *debug.BuildInfo) Provenance {
	p := Provenance{Release: Release, Commit: "unknown", Compat: Toolchain, Tag: buildTag}
	if info == nil {
		return p
	}
	p.GoVersion = info.GoVersion
	if p.Tag == "" {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			p.Tag = v
		}
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			if encoded, err := sri.CommitFromHex(s.Value); err == nil {
				p.Commit = encoded
			} else {
				p.Commit = s.Value
			}
		case "vcs.modified":
			p.Dirty = s.Value == "true"
		case "vcs.time":
			if t, err := time.Parse(time.RFC3339, s.Value); err == nil {
				p.CommitTime = t.UTC()
			}
		}
	}
	return p
}
