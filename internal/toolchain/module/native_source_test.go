package module_test

import (
	"fmt"
	"testing"

	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
)

func TestSourceLanguageManifest(t *testing.T) {
	for _, kind := range []string{"cxx", "objc", "objcxx"} {
		t.Run(kind, func(t *testing.T) {
			options := `compiler: "clang"`
			if kind != "objc" {
				options += `, cxx_std: "c++17", cxx_runtime: "libstdc++"`
			}
			mf, ds := module.ParseModFile(token.NewFile("mod.kg", manifest("app", fmt.Sprintf(`Source { %s: "native", package: "ui", when: "linux", %s }`, kind, options))))
			if len(ds) != 0 || len(mf.Sources) != 1 || mf.Sources[0].Language() != kind || mf.Sources[0].Compiler != "clang" || mf.Sources[0].Package != "ui" || mf.Sources[0].When != "linux" {
				t.Fatalf("%+v %+v", mf.Sources, ds)
			}
		})
	}
}

func TestSourceLanguageRejectsInvalidOptions(t *testing.T) {
	for name, record := range map[string]string{
		"no compiler":         `Source { cxx: "native", cxx_runtime: "libstdc++" }`,
		"no runtime":          `Source { cxx: "native", compiler: "g++" }`,
		"wrong runtime":       `Source { cxx: "native", compiler: "g++", cxx_runtime: "default" }`,
		"wrong std":           `Source { cxx: "native", compiler: "g++", cxx_runtime: "libstdc++", cxx_std: "c17" }`,
		"two kinds":           `Source { c: "native", objc: "native", compiler: "clang" }`,
		"C compiler override": `Source { c: "native", compiler: "gcc" }`,
		"ObjC std":            `Source { objc: "native", compiler: "clang", cxx_std: "c++17" }`,
		"relative compiler":   `Source { objc: "native", compiler: "../clang" }`,
	} {
		t.Run(name, func(t *testing.T) {
			_, ds := module.ParseModFile(token.NewFile("mod.kg", manifest("app", record)))
			if len(ds) == 0 || len(ds[0].Help) == 0 {
				t.Fatalf("diagnostic with help required: %+v", ds)
			}
		})
	}
}
