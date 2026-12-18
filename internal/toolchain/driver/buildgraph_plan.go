package driver

import (
	"encoding/json"

	"kigumi/internal/toolchain/artifact"
	"kigumi/internal/toolchain/buildgraph"
	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/native/link"
	"kigumi/internal/toolchain/version"
)

// PlanJSON is `kigumi build --plan`: the resolved graph as data, before any tool runs.
func PlanJSON(rg *ResolvedGraph, p *BuildProgram) string {
	out, _ := PlanJSONWithStats(rg, p)
	return out
}

// PlanJSONWithStats is PlanJSON plus how many artifact analyses the plan ran or reused.
func PlanJSONWithStats(rg *ResolvedGraph, p *BuildProgram) (string, PlanStats) {
	type plannedArtifact struct {
		*buildgraph.Artifact
		Resolved         buildconfig.Target         `json:"resolved"`
		Fingerprint      artifact.Fingerprint       `json:"fingerprint"`
		DeriveProvenance []schema.GeneratedArtifact `json:"deriveProvenance,omitempty"`
		Native           []NativeInput              `json:"native,omitempty"`
	}
	// resolvedFramework adds the winning descriptor's directory to the ref.
	type resolvedFramework struct {
		buildgraph.FrameworkRef
		Provider string                 `json:"provider,omitempty"`
		Tools    map[string]ToolProgram `json:"tools,omitempty"`
	}
	plan := struct {
		FormatVersion    int                        `json:"formatVersion"`
		Toolchain        version.Provenance         `json:"toolchain"`
		NativeToolchain  []string                   `json:"nativeToolchain,omitempty"`
		Request          buildgraph.Request         `json:"request"`
		Frameworks       []resolvedFramework        `json:"frameworks"`
		Secrets          []buildgraph.SecretRef     `json:"secrets"`
		Files            []buildgraph.FileRef       `json:"files"`
		ToolSteps        []buildgraph.ToolStep      `json:"toolSteps"`
		Artifacts        []plannedArtifact          `json:"artifacts"`
		Order            []string                   `json:"order"`
		DeriveProvenance []schema.GeneratedArtifact `json:"deriveProvenance,omitempty"`
	}{FormatVersion: version.BuildPlanFormatVersion, Toolchain: version.Current(), NativeToolchain: rg.options.CCompiler(), Request: rg.Graph.Request, Secrets: rg.Graph.Secrets, Files: rg.Graph.Files, ToolSteps: rg.Graph.ToolSteps, Artifacts: []plannedArtifact{}, Order: rg.Order}
	zigVersion := ""
	cache := newPlanCache(rg.options)
	if p != nil {
		plan.DeriveProvenance = p.Module.buildProvenance(p.Res)
		if cc, err := CCompilerFor(p.Module); err == nil {
			plan.NativeToolchain, zigVersion = cc, link.ZigVersionOf(cc)
		} else {
			cache.stats.ToolchainErrors = append(cache.stats.ToolchainErrors, err.Error())
		}
	}
	for i, f := range rg.Graph.Frameworks {
		provider := ""
		var tools map[string]ToolProgram
		if i < len(rg.Frameworks) {
			provider = rg.Frameworks[i].Dir
			tools = rg.Frameworks[i].Tools
		}
		plan.Frameworks = append(plan.Frameworks, resolvedFramework{FrameworkRef: f, Provider: provider, Tools: tools})
	}
	artifactFacts := make([]*planFacts, len(rg.Graph.Artifacts))
	for i, a := range rg.Graph.Artifacts {
		var facts *planFacts
		if p != nil {
			facts = cache.artifactFacts(p, a, rg.Targets[i])
		}
		artifactFacts[i] = facts
		fp := CurrentFingerprint(rg.Targets[i], zigVersion)
		fp.CapabilityProvision, fp.CapabilityReasons = cache.provision(rg.Targets[i]), facts.reasons(rg.Targets[i])
		var prov []schema.GeneratedArtifact
		if facts != nil {
			prov = facts.provenance
		}
		plan.Artifacts = append(plan.Artifacts, plannedArtifact{a, rg.Targets[i], fp, prov, nil})
	}
	if p != nil {
		for i := range plan.Artifacts {
			seen := map[int]bool{}
			merged := &Module{compiler: p.Module.compiler, target: rg.Targets[i]}
			var collect func(int) error
			collect = func(id int) error {
				if seen[id] {
					return nil
				}
				seen[id] = true
				a := rg.Graph.Artifacts[id]
				if facts := artifactFacts[id]; facts != nil {
					if err := merged.mergeNative(&Module{NativeInputs: facts.native}); err != nil {
						return err
					}
				}
				for _, used := range a.Uses {
					if err := collect(used); err != nil {
						return err
					}
				}
				return nil
			}
			err := collect(i)
			if err == nil {
				err = merged.finishNative()
			}
			if err == nil {
				err = merged.finishPlannedSystemSources(rg.Graph.Artifacts[i].CFlags)
			}
			if err != nil {
				cache.stats.EntryErrors = append(cache.stats.EntryErrors, err.Error())
			}
			plan.Artifacts[i].Native = merged.NativeInputs
			plan.Artifacts[i].Fingerprint.NativeDigest = nativeInputDigest(merged.NativeInputs)
		}
	}

	out, _ := json.MarshalIndent(plan, "", "  ")
	return string(out) + "\n", cache.finish()
}
