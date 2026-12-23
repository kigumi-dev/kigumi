package sem_test

import (
	"os"
	"path/filepath"
	"testing"

	"kigumi/internal/compiler/sem"
	devfixture "kigumi/internal/devkit/fixture"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

// A check on a shared std unit reports what a check on its own fresh unit, and one with no unit, report.
func TestStdUnitDifferential(t *testing.T) {
	files, err := devfixture.Corpus("../../..", "sem")
	if err != nil {
		t.Fatal(err)
	}
	files = devfixture.ShardPaths(files)
	for i := 0; i < len(files); i += 3 {
		path := files[i]
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			fx := parseFixture(t, path)
			if fx.opt("stage", "sem") == "driver" || fx.opt("mir", "") == "planned" {
				t.Skip("not checked by the plain sem pipeline")
			}
			run := func(mode string) string {
				mod := buildModule(t, fx)
				switch mode {
				case "none":
					mod.Sources = &token.SourceStore{}
				default:
					mod.SetUnitMode(mode)
				}
				return outcome(sem.CheckWith(mod, schema.GenerateDerive))
			}
			want := run("fresh")
			for _, mode := range []string{"none", "shared", "shared"} {
				if got := run(mode); got != want {
					t.Errorf("%s differs from a fresh unit:\n%s", mode, firstDifference(want, got))
				}
			}
		})
	}
}

// The unit stays as it was built, however many checks use it.
func TestStdUnitUnchangedByChecks(t *testing.T) {
	files, err := devfixture.Corpus("../../..", "sem")
	if err != nil {
		t.Fatal(err)
	}
	files = devfixture.ShardPaths(files)
	stride := 25
	if os.Getenv("KIGUMI_UNIT_VERIFY_ALL") != "" {
		stride = 1
	}
	for i := 0; i < len(files); i += stride {
		path := files[i]
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			fx := parseFixture(t, path)
			if fx.opt("stage", "sem") == "driver" || fx.opt("mir", "") == "planned" {
				t.Skip("not checked by the plain sem pipeline")
			}
			mod := buildModule(t, fx)
			mod.SetUnitMode("verify")
			sem.CheckWith(mod, schema.GenerateDerive)
		})
	}
}

// No function value in a std unit may point back into the unit, so a copy of it stays private.
func TestStdUnitHoldsNoFuncs(t *testing.T) {
	std := semfixture.LoadStd(t, "../../../std")
	mod := &sem.Module{Packages: std}
	mod.SetUnitMode("fresh")
	res := sem.CheckWith(mod, schema.GenerateDerive)
	if n := res.CopiedFuncs(); n != 0 {
		t.Fatalf("%d function values in the checked std", n)
	}
}
