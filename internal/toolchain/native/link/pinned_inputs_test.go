package link

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
)

func TestPrefixMapFlagResolvesRelativeMapDirs(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	o := buildconfig.CompilerOptions{
		Cwd: cwd,
		PrefixMaps: []buildconfig.PrefixMap{
			{Dir: "app", Prefix: "."},
			{Dir: "./app", Prefix: "/duplicate"},
			{Dir: "/abs/shared", Prefix: "/k"},
		},
	}
	got := PrefixMapFlag(o)
	want := []string{
		"-ffile-prefix-map=" + filepath.Join(cwd, "app") + "=.",
		"-ffile-prefix-map=/abs/shared=/k",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("PrefixMapFlag = %q, want %q", got, want)
	}
}

func TestPinnedInputMatchesRelativePrefixMapDir(t *testing.T) {
	cwd := t.TempDir()
	buildDir := t.TempDir()
	o := buildconfig.CompilerOptions{
		Cwd:        cwd,
		PrefixMaps: []buildconfig.PrefixMap{{Dir: "app", Prefix: "."}},
	}
	in := filepath.Join(cwd, "app", "main.c")
	got, err := PinnedInput(o, buildDir, in)
	if err != nil {
		t.Fatal(err)
	}
	if got != in {
		t.Fatalf("PinnedInput under a relative prefix-map root = %q, want absolute %q", got, in)
	}

	// A file under the build directory is still named relative to it.
	built := filepath.Join(buildDir, "runtime.c")
	got, err = PinnedInput(o, buildDir, built)
	if err != nil {
		t.Fatal(err)
	}
	if got != "runtime.c" {
		t.Fatalf("PinnedInput under build dir = %q, want runtime.c", got)
	}

	// A relative build dir is resolved like a relative input path.
	got, err = PinnedInput(o, ".", filepath.Join(cwd, "app", "main.c"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Rel(cwd, in)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("PinnedInput with relative dir = %q, want %q", got, want)
	}
}
