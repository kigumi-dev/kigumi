package module

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

// Toolchain is the manifest's toolchain pin. Kigumi compatibility and source
// identity live under kigumi; the native compiler version lives under zig.
type Toolchain struct {
	Span   token.Span
	Kigumi ToolchainKigumi
	Zig    ToolchainZig
}

type ToolchainKigumi struct {
	Span    token.Span
	Version string
	Source  *ToolchainSource
}

type ToolchainSource struct {
	Span   token.Span
	Repo   string
	Tag    string
	Commit string
}

type ToolchainZig struct {
	Span    token.Span
	Version string
}

var sourceRepoPattern = regexp.MustCompile(`^[a-z0-9.-]+/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
var sourceTagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+~-]*$`)

// ToolchainRecordSpec is the record schema shared by mod.kg and workspace.kg.
func ToolchainRecordSpec() RecordSpec {
	return RecordSpec{Nested: map[string]RecordSpec{
		"kigumi": {
			Head:   "Kigumi",
			Fields: []string{"version"},
			Nested: map[string]RecordSpec{
				"source": {Head: "Source", Fields: []string{"repo", "tag", "commit"}},
			},
		},
		"zig": {Head: "Zig", Fields: []string{"version"}},
	}}
}

// ToolchainFromRecord validates a decoded Toolchain record.
func ToolchainFromRecord(r Record) (Toolchain, []diag.Diagnostic) {
	var tc Toolchain
	var ds []diag.Diagnostic
	tc.Span = r.Span
	kg, ok := r.Nested["kigumi"]
	if !ok {
		return tc, []diag.Diagnostic{diag.Errorf(diag.Location{Span: r.Span}, "Toolchain needs `kigumi: Kigumi { version: ... }`").WithHelp(`write Toolchain { kigumi: Kigumi { version: ">=0.1" } }`)}
	}
	tc.Kigumi.Span = kg.Span
	tc.Kigumi.Version = kg.Fields["version"]
	switch {
	case tc.Kigumi.Version == "":
		ds = append(ds, diag.Errorf(diag.Location{Span: kg.Span}, "Toolchain.kigumi needs a `version` constraint").WithHelp(`write kigumi: Kigumi { version: ">=0.1" }`))
	default:
		if _, err := ParseVersionRange(tc.Kigumi.Version); err != nil {
			ds = append(ds, diag.Errorf(diag.Location{Span: kg.Span}, fmt.Sprintf("Toolchain.kigumi.version: %v", err)).WithHelp(`write a semver constraint such as ">=0.1"`))
		}
	}
	if srcRec, ok := kg.Nested["source"]; ok {
		src := &ToolchainSource{Span: srcRec.Span, Repo: srcRec.Fields["repo"], Tag: srcRec.Fields["tag"], Commit: srcRec.Fields["commit"]}
		tc.Kigumi.Source = src
		ds = append(ds, validateToolchainSource(src, srcRec)...)
	}
	if zr, ok := r.Nested["zig"]; ok {
		tc.Zig.Span = zr.Span
		tc.Zig.Version = zr.Fields["version"]
		if tc.Zig.Version == "" {
			ds = append(ds, diag.Errorf(diag.Location{Span: zr.Span}, "Toolchain.zig needs a `version`").WithHelp(`write zig: Zig { version: "0.17.0" }`))
		} else if err := ValidZigVersion(tc.Zig.Version); err != nil {
			ds = append(ds, diag.Errorf(diag.Location{Span: zr.Span}, err.Error()).WithHelp(`write zig: Zig { version: "0.17.0" }`))
		}
	}
	return tc, ds
}

// ToolchainCompatibilityDiags reports a constraint this compiler release does
// not satisfy. Shape errors are reported by ToolchainFromRecord instead.
func ToolchainCompatibilityDiags(tc Toolchain, release string) []diag.Diagnostic {
	if tc.Kigumi.Version == "" {
		return nil
	}
	rng, err := ParseVersionRange(tc.Kigumi.Version)
	if err != nil || rng.AcceptsString("v"+release) {
		return nil
	}
	span := tc.Kigumi.Span
	if span.Start == 0 && span.End == 0 {
		span = tc.Span
	}
	return []diag.Diagnostic{diag.Warnf(diag.Location{Span: span}, fmt.Sprintf("this module needs kigumi %s; this toolchain is %s", tc.Kigumi.Version, release)).WithHelp(fmt.Sprintf("run `kigumi toolchain update` or `kigumi toolchain switch` to select kigumi %s", tc.Kigumi.Version))}
}

func validateToolchainSource(src *ToolchainSource, rec Record) []diag.Diagnostic {
	var ds []diag.Diagnostic
	bad := func(msg, help string) {
		ds = append(ds, diag.Errorf(diag.Location{Span: rec.Span}, msg).WithHelp(help))
	}
	if src.Repo == "" {
		bad("Toolchain source needs a `repo`", `write repo: "github.com/kigumi-dev/kigumi"`)
	} else if strings.Contains(src.Repo, "://") || strings.ContainsAny(src.Repo, " \t\r\n\\") || strings.HasSuffix(src.Repo, ".git") || !sourceRepoPattern.MatchString(src.Repo) || strings.Contains(src.Repo, "..") {
		bad(fmt.Sprintf("Toolchain source repo %q must be a bare `host/owner/repo`", src.Repo), `write repo: "github.com/kigumi-dev/kigumi"`)
	}
	hasTag, hasCommit := src.Tag != "", src.Commit != ""
	switch {
	case hasTag && hasCommit:
		bad("Toolchain source takes either `tag` or `commit`, not both", `keep one selector: tag: "v0.1.0" or commit: "sha1-..."`)
	case !hasTag && !hasCommit:
		bad("Toolchain source needs a `tag` or `commit`", `write tag: "v0.1.0" or commit: "sha1-..."`)
	case hasTag:
		if !sourceTagPattern.MatchString(src.Tag) || strings.Contains(src.Tag, "..") {
			bad(fmt.Sprintf("Toolchain source tag %q is not a valid git tag name", src.Tag), `write a tag such as "v0.1.0"`)
		}
	case hasCommit:
		if _, err := ParseCommitID(src.Commit); err != nil {
			bad(fmt.Sprintf("Toolchain source commit: %v", err), `write a full SRI commit id such as "sha1-..." or "sha256-..."`)
		}
	}
	return ds
}

// KigumiVersion returns the declared compatibility constraint.
func (mf ModFile) KigumiVersion() string { return mf.Toolchain.Kigumi.Version }

// KigumiVersionAccepts reports whether the declared constraint accepts release.
func (mf ModFile) KigumiVersionAccepts(release string) bool {
	rng, err := ParseVersionRange(mf.KigumiVersion())
	return err == nil && rng.AcceptsString("v"+release)
}

// ZigVersion returns the declared Zig version, or "" when unpinned.
func (mf ModFile) ZigVersion() string { return mf.Toolchain.Zig.Version }

// SourceCommit returns the exact pinned compiler commit when the root declares one.
func (mf ModFile) SourceCommit() (CommitID, bool, error) {
	src := mf.Toolchain.Kigumi.Source
	if src == nil || src.Commit == "" {
		return CommitID{}, false, nil
	}
	c, err := ParseCommitID(src.Commit)
	if err != nil {
		return CommitID{}, true, err
	}
	return c, true, nil
}

// ReadToolchainForSelection reads only a manifest or workspace's Toolchain
// record for compiler switching. Shape errors are left for normal command
// loading to report; compatibility is deliberately not checked here.
func ReadToolchainForSelection(path string) (Toolchain, bool, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return Toolchain{}, false, err
	}
	specs := manifestSpecs()
	if filepath.Base(path) == WorkspaceFileName {
		specs = map[string]RecordSpec{
			"Workspace": {Fields: []string{"format"}},
			"Member":    {Fields: []string{"path"}},
			"Toolchain": ToolchainRecordSpec(),
		}
	}
	f := token.NewFile(filepath.Base(path), src)
	recs, _ := ParseRecordsWithSpec(f, specs)
	for _, r := range recs {
		if r.Kind != "Toolchain" {
			continue
		}
		tc, ds := ToolchainFromRecord(r)
		if len(ds) > 0 {
			return Toolchain{}, false, nil
		}
		return tc, true, nil
	}
	return Toolchain{}, false, nil
}
