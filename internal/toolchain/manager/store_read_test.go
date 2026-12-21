package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/sri"
)

func TestInstalledMetadataReadOnce(t *testing.T) {
	t.Setenv("KIGUMI_TOOLCHAIN_HOME", t.TempDir())
	t.Setenv("KIGUMI_TOOLCHAIN", "")
	for _, row := range []struct{ hex, tag string }{{"b", "v9.0.0"}, {"c", "v10.0.0"}} {
		commit, err := sri.CommitFromHex(strings.Repeat(row.hex, 40))
		if err != nil {
			t.Fatal(err)
		}
		writeStoredFakeToolchain(t, commit, row.tag)
	}
	reads := map[string]int{}
	artifacts := readInstalledArtifacts(testOptions(), func(path string) ([]byte, error) {
		reads[path]++
		return os.ReadFile(path)
	})
	if len(artifacts) != 2 {
		t.Fatalf("installed artifacts = %+v", artifacts)
	}
	if len(reads) != 2 {
		t.Fatalf("metadata reads = %v, want one per artifact", reads)
	}
	for path, count := range reads {
		if count != 1 || filepath.Base(path) != "metadata.json" {
			t.Fatalf("%s read %d times", path, count)
		}
	}
}
