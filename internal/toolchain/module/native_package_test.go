package module_test

import (
	"fmt"
	"strings"
	"testing"

	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
)

func TestNativePackageRecords(t *testing.T) {
	for _, pkg := range []string{".", "backend/gtk", "backend/cocoa"} {
		t.Run(pkg, func(t *testing.T) {
			src := manifest("app", fmt.Sprintf("Source { c: \"native\", package: %q }\nSource { asm: \"boot.S\", package: %q }\nLink { library: \"m\", package: %q }\n", pkg, pkg, pkg))
			mf, ds := module.ParseModFile(token.NewFile("mod.kg", src))
			if len(ds) != 0 {
				t.Fatalf("diagnostics: %+v", ds)
			}
			if len(mf.Sources) != 2 || mf.Sources[0].Package != pkg || mf.Sources[1].Package != pkg || mf.Links[0].Package != pkg {
				t.Fatalf("manifest: %+v", mf)
			}
		})
	}
	for _, pkg := range []string{"", "/abs", "../outside", "a/../b", "./a", "a/", `a\b`, "C:/a"} {
		for _, record := range []string{"Source { c: \"native.c\", package: %q }\n", "Link { library: \"m\", package: %q }\n"} {
			_, ds := module.ParseModFile(token.NewFile("mod.kg", manifest("app", fmt.Sprintf(record, pkg))))
			if len(ds) == 0 || !strings.Contains(fmt.Sprint(ds), "package directory relative") {
				t.Errorf("package %q: %+v", pkg, ds)
			}
		}
	}
}
