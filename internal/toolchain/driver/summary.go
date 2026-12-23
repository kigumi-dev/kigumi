package driver

import (
	"fmt"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/toolchain/artifact"
	"kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/policy"
)

// Summary is the build summary `kigumi build` prints after a successful build:
// the policy it ran under and what that policy let through.
type Summary struct {
	Policy         policy.BuildPolicy
	Dependencies   []string
	LocalOverrides []string
	HostInputs     []string
	NativeInputs   []string
	// Resources is ResourceReport's per-root lines; always reported,
	// strict profiles additionally gate the build on these.
	Resources []string
	// Capabilities is the reason graph's build-output half: the public
	// vocabulary of runtime features this build's reachable code draws on.
	Capabilities []string
	// ReproducibleChecked is true once --reproducible ran both builds; a mismatch
	// stops the build first, so Reproducible is then always true.
	ReproducibleChecked bool
	Reproducible        bool
	DeriveProvenance    []schema.GeneratedArtifact
	// Linking and Size are each build's resolved C library form and size settings, prefixed by artifact name in a build program.
	Linking []string
	Size    []string
}

func (s Summary) Render() string {
	if diag.Pretty() {
		return s.renderPretty()
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "build summary:\n  policy: %s\n", s.Policy.String())
	sb.WriteString("  dependencies: ")
	writeListOrNone(&sb, s.Dependencies)
	sb.WriteString("  local overrides: ")
	writeListOrNone(&sb, s.LocalOverrides)
	sb.WriteString("  host inputs: ")
	writeListOrNone(&sb, s.HostInputs)
	sb.WriteString("  resources: ")
	writeListOrNone(&sb, s.Resources)
	sb.WriteString("  capabilities: ")
	writeListOrNone(&sb, s.Capabilities)
	writeIfAny(&sb, "  native inputs: ", s.NativeInputs)
	writeIfAny(&sb, "  linking: ", s.Linking)
	writeIfAny(&sb, "  size: ", s.Size)
	sb.WriteString("  derive generators: ")
	writeListOrNone(&sb, deriveProvenanceLines(s.DeriveProvenance))
	sb.WriteString("  build isolation: trusted host (not sandboxed)\n")
	sb.WriteString("  reproducibility: ")
	switch {
	case s.ReproducibleChecked && s.Reproducible:
		sb.WriteString("verified (two independent builds produced identical output)\n")
	case s.ReproducibleChecked:
		sb.WriteString("failed (two independent builds disagreed)\n")
	default:
		sb.WriteString("not verified (pass --reproducible to verify)\n")
	}
	return sb.String()
}

func (s Summary) renderPretty() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s %s %s\n", diag.Cyan("╭─"), diag.IconBuild, diag.Bold("build summary"))
	row := func(icon, label, value string) {
		fmt.Fprintf(&sb, "%s %s %s %s\n", diag.Cyan("│"), icon, diag.Bold(label+":"), value)
	}
	list := func(items []string) string {
		if len(items) == 0 {
			return diag.Dim("none")
		}
		return strings.Join(items, ", ")
	}
	row(diag.IconShield, "policy", s.Policy.String())
	row(diag.IconPackage, "dependencies", list(s.Dependencies))
	if len(s.LocalOverrides) > 0 {
		row(diag.IconOverrides, "local overrides", diag.Yellow(strings.Join(s.LocalOverrides, ", ")))
	} else {
		row(diag.IconOverrides, "local overrides", diag.Dim("none"))
	}
	row(diag.IconHost, "host inputs", list(s.HostInputs))
	row(diag.IconResource, "resources", list(s.Resources))
	row(diag.IconCapability, "capabilities", list(s.Capabilities))
	if len(s.NativeInputs) > 0 {
		row(diag.IconNative, "native inputs", strings.Join(s.NativeInputs, ", "))
	}
	if len(s.Linking) > 0 {
		row(diag.IconLink, "linking", strings.Join(s.Linking, ", "))
	}
	if len(s.Size) > 0 {
		row(diag.IconSize, "size", strings.Join(s.Size, ", "))
	}
	row(diag.IconGear, "derive generators", list(deriveProvenanceLines(s.DeriveProvenance)))
	row(diag.IconShield, "build isolation", diag.Yellow("trusted host (not sandboxed)"))
	repro := "not verified (pass --reproducible to verify)"
	switch {
	case s.ReproducibleChecked && s.Reproducible:
		repro = diag.Green("verified (two independent builds produced identical output)")
	case s.ReproducibleChecked:
		repro = diag.Red("failed (two independent builds disagreed)")
	default:
		repro = diag.Dim(repro)
	}
	row(diag.IconCycle, "reproducibility", repro)
	fmt.Fprintf(&sb, "%s\n", diag.Cyan("╰─"))
	return sb.String()
}

func deriveProvenanceLines(items []schema.GeneratedArtifact) []string {
	out := make([]string, len(items))
	for i, g := range items {
		name := ""
		if g.Origin != nil {
			name = g.Origin.Name
		}
		out[i] = fmt.Sprintf("%s on %s (%s)", g.Generator, name, artifact.ShortHash(g.ContentHash))
	}
	return out
}

func writeIfAny(sb *strings.Builder, label string, items []string) {
	if len(items) > 0 {
		sb.WriteString(label)
		writeListOrNone(sb, items)
	}
}

func writeListOrNone(sb *strings.Builder, items []string) {
	if len(items) == 0 {
		sb.WriteString("none\n")
		return
	}
	sb.WriteString(strings.Join(items, ", "))
	sb.WriteString("\n")
}
