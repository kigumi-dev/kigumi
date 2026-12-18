package driver

import (
	"fmt"

	"kigumi/internal/backend/vm"
	"kigumi/internal/toolchain/artifact"
)

type NativeTestBuildEvidence struct {
	ID          string               `json:"id"`
	File        string               `json:"file"`
	Line        int                  `json:"line"`
	Build       BuildReport          `json:"build"`
	Fingerprint artifact.Fingerprint `json:"fingerprint"`
}

func recordNativeTestBuild(tc vm.Case, exe string, build BuildReport, sink func(NativeTestBuildEvidence) error) error {
	fingerprint, present, err := artifact.ReadFingerprintSidecar(exe)
	if err != nil {
		return fmt.Errorf("read native build fingerprint for %s: %w", tc.ID, err)
	}
	if !present {
		return fmt.Errorf("native build fingerprint is missing for %s", tc.ID)
	}
	evidence := NativeTestBuildEvidence{ID: tc.ID.String(), File: tc.Site.File, Line: tc.Site.Line, Build: build, Fingerprint: fingerprint}
	if err := sink(evidence); err != nil {
		return fmt.Errorf("record native build for %s: %w", tc.ID, err)
	}
	return nil
}
