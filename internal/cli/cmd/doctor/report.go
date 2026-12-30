package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/version"
	"kigumi/internal/toolchain/zig"
)

// field is one resolved value, its source, and whether it is usable.
type field struct {
	Value  string `json:"value"`
	Source string `json:"source"`
	Status string `json:"status"`
}

// diagnostic is one version problem the report found: a manifest this
// toolchain cannot read, or a `kigumi` requirement it does not meet.
type diagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Source   string `json:"source,omitempty"`
}

// manifest is the module manifest's toolchain requirement compared with this
// build. A module's Toolchain.kigumi.version names the compatibility range it was written
// for, which is also the manifest and metadata format contract it assumes;
// RequiredKigumi and Toolchain are set only on a mismatch, so an equal
// version keeps the field shape previous reports had.
type manifest struct {
	field
	RequiredKigumi string `json:"requiredKigumi,omitempty"`
	Toolchain      string `json:"toolchain,omitempty"`
}

// report is the full doctor snapshot.
type report struct {
	version.Provenance
	Module      manifest     `json:"module"`
	Diagnostics []diagnostic `json:"diagnostics"`
	Std         field        `json:"std"`
	Catalog     catalogField `json:"catalog"`
	Target      field        `json:"target"`
	CCompiler   field        `json:"cCompiler"`
	Zig         field        `json:"zig"`
	PathZig     field        `json:"pathZig"`
	ModCache    field        `json:"modCache"`
	Formats     struct {
		Schema    int `json:"schema"`
		ModJSON   int `json:"modJson"`
		BuildPlan int `json:"buildPlan"`
		TestEvent int `json:"testEvent"`
	} `json:"formatVersions"`
}

// buildReport resolves the session and the host environment into a report.
func buildReport(s session.Session) report {
	r := report{Provenance: version.Current()}
	mf := loadManifestFile()
	r.Module, r.Diagnostics = manifestField(mf)
	if r.Diagnostics == nil {
		// Always an array: a machine reader should not need a null check.
		r.Diagnostics = []diagnostic{}
	}
	r.Std = stdField(s)
	var diags []diagnostic
	r.Catalog, diags = catalogReport(s.StdRoot())
	r.Diagnostics = append(r.Diagnostics, diags...)
	r.Target = targetField(s)
	want := mf.mod.ZigVersion()
	zr := resolveZig(s, want)
	r.CCompiler = ccompilerField(s, want, zr)
	r.Zig = zigField(want, zr)
	r.PathZig = pathZigField()
	r.ModCache = modCacheField()
	r.Formats.Schema = version.SchemaFormatVersion
	r.Formats.ModJSON = version.ModJSONFormatVersion
	r.Formats.BuildPlan = version.BuildPlanFormatVersion
	r.Formats.TestEvent = driver.TestEventFormatVersion
	return r
}

type manifestFile struct {
	mod module.ModFile
	ok  bool
	err error
}

func loadManifestFile() manifestFile {
	mf, ok, err := module.ReadModFile(".")
	return manifestFile{mod: mf, ok: ok, err: err}
}

func resolveZig(s session.Session, want string) zig.Resolved {
	root, err := session.ZigStoreRoot()
	if err != nil {
		root = ""
	}
	return zig.ForModule(root, session.ZigPath(), want)
}

func stdField(s session.Session) field {
	path := s.StdRoot()
	source := "default (embedded copy, or a std/ directory found near the executable or working directory)"
	if s.Std != "" {
		source = "--std"
	} else if _, ambient := s.AmbientStd(); ambient {
		source = "$KIGUMI_STD"
	}
	f := field{Value: path, Source: source, Status: "ok"}
	info, err := os.Stat(path)
	switch {
	case err != nil:
		if os.IsNotExist(err) {
			f.Status = "missing"
		} else {
			f.Status = "invalid"
		}
	case !info.IsDir():
		f.Status = "invalid"
	default:
		if prelude, err := os.Stat(filepath.Join(path, "prelude")); err != nil || !prelude.IsDir() {
			f.Status = "invalid"
		}
	}
	return f
}

func targetField(s session.Session) field {
	t, err := s.Target()
	if err != nil {
		return field{Status: "invalid", Source: "--target/--sys/--allocator/--profile/--stack-profile"}
	}
	if s.Triple != "" {
		return field{Value: t.Triple, Source: "--target", Status: "ok"}
	}
	return field{Value: t.OS + "/" + t.Arch, Source: "host default", Status: "ok"}
}

func ccompilerField(s session.Session, want string, r zig.Resolved) field {
	if want != "" {
		switch {
		case r.Path == "":
			return field{Value: fmt.Sprintf("pin %s not resolved: %s", want, r.Err), Source: r.Source, Status: "missing"}
		case r.Mismatch:
			return field{Value: fmt.Sprintf("%s cc (%s, pin %s not satisfied)", r.Path, r.Version, want), Source: "Toolchain.zig (" + r.Source + ")", Status: "mismatch"}
		case r.Err != nil:
			return field{Value: fmt.Sprintf("%s cc (version unknown: %s; pin %s)", r.Path, r.Err, want), Source: "Toolchain.zig (" + r.Source + ")", Status: "unknown"}
		default:
			return field{Value: r.Path + " cc", Source: "Toolchain.zig (" + r.Source + ")", Status: "ok"}
		}
	}
	if r.Err != nil {
		return field{Value: r.Err.Error(), Source: r.Source, Status: "missing"}
	}
	return field{Value: r.Path + " cc", Source: r.Source, Status: "ok"}
}

// zigField reports the shared unpinned or pinned zig resolution without fetching.
func zigField(want string, r zig.Resolved) field {
	switch {
	case r.Path == "":
		status := "missing"
		if want == "" {
			return field{Value: r.Err.Error(), Source: r.Source, Status: status}
		}
		return field{Value: fmt.Sprintf("pin %s not resolved: %s", want, r.Err), Source: r.Source, Status: status}
	case want == "":
		return field{Value: r.Path, Source: r.Source, Status: "ok"}
	case r.Mismatch:
		return field{Value: fmt.Sprintf("%s (%s, pin %s not satisfied)", r.Path, r.Version, want), Source: r.Source, Status: "mismatch"}
	case r.Err != nil:
		return field{Value: fmt.Sprintf("%s (version unknown: %s; pin %s)", r.Path, r.Err, want), Source: r.Source, Status: "unknown"}
	default:
		return field{Value: fmt.Sprintf("%s (%s, satisfies pin %s)", r.Path, r.Version, want), Source: r.Source, Status: "ok"}
	}
}

// pathZigField shows the zig on PATH for information only; builds never use it.
func pathZigField() field {
	p, err := session.CompilerOptions().ToolLookup()("zig")
	if err != nil {
		return field{Source: "PATH (unused)", Status: "absent"}
	}
	return field{Value: p, Source: "PATH (unused)", Status: "ok"}
}

func modCacheField() field {
	dir, err := os.UserCacheDir()
	if err != nil {
		return field{Status: "unknown", Source: "os.UserCacheDir"}
	}
	return field{Value: dir + "/kigumi/mod", Source: "os.UserCacheDir()/kigumi/mod (no override today)", Status: "ok"}
}

// manifestField compares the manifest's `kigumi` minimum with the running
// toolchain, using the same at-least rule the loader checks; a version
// mismatch is a warning, while a manifest that cannot be read is an error.
func manifestField(loaded manifestFile) (manifest, []diagnostic) {
	source := "mod.kg"
	mf, ok, err := loaded.mod, loaded.ok, loaded.err
	if !ok {
		return manifest{field: field{Source: source, Status: "missing"}}, nil
	}
	// ReadModFile still returns the parsed manifest when it rejects it, so
	// a requirement this toolchain misses is reported as a mismatch (with
	// what the module expects and what it runs on) rather than a bare
	// "invalid" row; a manifest written for a newer toolchain is rejected by
	// the loader with exactly this requirement.
	pin := mf.KigumiVersion()
	if pin != "" {
		rng, parseErr := module.ParseVersionRange(pin)
		if parseErr != nil {
			// An unparsable constraint is a malformed manifest, not a
			// requirement this release fails to satisfy.
			msg := firstLine(parseErr.Error())
			if err != nil {
				msg = firstLine(err.Error())
			}
			return manifest{field: field{Value: msg, Source: source, Status: "invalid"}},
				[]diagnostic{{Code: "manifest-invalid", Severity: "error", Message: msg, Source: source}}
		}
		if !rng.AcceptsString("v" + version.Release) {
			msg := fmt.Sprintf("mod.kg requires kigumi %s; this toolchain is %s (schema=%d modJson=%d buildPlan=%d testEvent=%d)",
				pin, version.Release, version.SchemaFormatVersion, version.ModJSONFormatVersion,
				version.BuildPlanFormatVersion, driver.TestEventFormatVersion)
			return manifest{
					field:          field{Value: fmt.Sprintf("needs kigumi %s; this toolchain is %s", pin, version.Release), Source: source, Status: "mismatch"},
					RequiredKigumi: pin,
					Toolchain:      version.Release,
				},
				[]diagnostic{{Code: "toolchain-mismatch", Severity: "warning", Message: msg, Source: source}}
		}
	}
	if err != nil {
		msg := firstLine(err.Error())
		return manifest{field: field{Value: msg, Source: source, Status: "invalid"}},
			[]diagnostic{{Code: "manifest-invalid", Severity: "error", Message: msg, Source: source}}
	}
	if pin == "" {
		msg := "mod.kg has no toolchain requirement, so it was not compared with this toolchain"
		return manifest{field: field{Source: source, Status: "unversioned"}},
			[]diagnostic{{Code: "manifest-unversioned", Severity: "warning", Message: msg, Source: source}}
	}
	return manifest{field: field{Value: pin, Source: source, Status: "ok"}}, nil
}

// firstLine keeps a multi-line parse diagnostic to its first line, where the
// file, code and message are, so the text report stays one row per finding.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
