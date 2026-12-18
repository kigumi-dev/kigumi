package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/toolchain/driver"
)

const releaseNativeBuildFile = "tests-native-builds.jsonl"

type releaseNativeBuilds struct {
	file *os.File
	ids  map[string]bool
}

type releaseTestEvidence struct {
	releaseTestEvent
	NativeBuilds     string `json:"nativeBuilds,omitempty"`
	NativeBuildCount int    `json:"nativeBuildCount,omitempty"`
}

func openReleaseNativeBuilds(dir string) (*releaseNativeBuilds, error) {
	file, err := os.Create(filepath.Join(dir, releaseNativeBuildFile))
	if err != nil {
		return nil, err
	}
	return &releaseNativeBuilds{file: file, ids: map[string]bool{}}, nil
}

func (b *releaseNativeBuilds) record(e driver.NativeTestBuildEvidence) error {
	if e.ID == "" || b.ids[e.ID] {
		return fmt.Errorf("missing or duplicate native build test ID %q", e.ID)
	}
	if err := json.NewEncoder(b.file).Encode(e); err != nil {
		return err
	}
	b.ids[e.ID] = true
	return nil
}

func (b *releaseNativeBuilds) close() error {
	if b == nil || b.file == nil {
		return nil
	}
	file := b.file
	b.file = nil
	return file.Close()
}

func (b *releaseNativeBuilds) evidence(summary releaseTestEvent) releaseTestEvidence {
	e := releaseTestEvidence{releaseTestEvent: summary}
	if b != nil {
		e.NativeBuilds = releaseNativeBuildFile
		e.NativeBuildCount = len(b.ids)
	}
	return e
}

func (b *releaseNativeBuilds) verify(events []releaseTestEvent) error {
	if b == nil {
		return nil
	}
	passed := map[string]bool{}
	for _, e := range events {
		if e.Type == "suiteEnd" && e.Passed != len(b.ids) {
			return fmt.Errorf("native build evidence does not match the suite summary")
		}
		if e.Type != "testPass" {
			continue
		}
		if passed[e.ID] || !b.ids[e.ID] {
			return fmt.Errorf("native test %q has no unique build evidence", e.ID)
		}
		passed[e.ID] = true
	}
	if len(passed) != len(b.ids) {
		return fmt.Errorf("native build evidence does not match executed tests")
	}
	return nil
}
