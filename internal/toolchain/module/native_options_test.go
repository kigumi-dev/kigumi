package module_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
)

func TestNativeDeclarationsManifest(t *testing.T) {
	mf, ds := module.ParseModFile(token.NewFile("mod.kg", manifest("app", `
Native { package: "ui", when: "linux_arm64", include: ["include", "/opt/sdk/include"], define: ["GUI=1"], cflags: ["-fblocks"], ldflags: ["-Wl,--export-dynamic"], sysroot: "/opt/sdk" }
Link { package: "ui", when: "darwin", framework: "Cocoa", frameworkSearch: "/opt/sdk/Frameworks", rpath: "@loader_path/lib" }
Header { path: "wrapper.h", package: "ui", when: "hosted", include: ["include"], define: ["GUI=1"] }
Source { c: "native", when: "linux" }
`)))
	if len(ds) != 0 {
		t.Fatalf("%+v", ds)
	}
	if len(mf.Native) != 1 || mf.Native[0].When != "linux_arm64" || len(mf.Native[0].Include) != 2 || mf.Links[0].Framework != "Cocoa" || mf.Headers[0].Define[0] != "GUI=1" || mf.Sources[0].When != "linux" {
		t.Fatalf("%+v", mf)
	}
}

func TestNativeDeclarationsRejectMalformed(t *testing.T) {
	for name, record := range map[string]string{
		"unknown target":            `Link { library: "m", when: "linx" }`,
		"target prefix":             `Native { when: "ignored_linux" }`,
		"wrong list":                `Native { include: "include" }`,
		"empty include":             `Native { include: [""] }`,
		"escaping include":          `Native { include: ["../other"] }`,
		"invalid define":            `Native { define: ["1BAD=2"] }`,
		"empty flag":                `Native { cflags: [""] }`,
		"untracked path flag":       `Native { cflags: ["-I/opt/sdk"] }`,
		"untracked link flag":       `Native { ldflags: ["-Lother"] }`,
		"untracked linker script":   `Native { ldflags: ["-Wl,--version-script=exports.map"] }`,
		"untracked compiler config": `Native { cflags: ["--config=options.cfg"] }`,
		"library path":              `Link { framework: "/Cocoa" }`,
	} {
		t.Run(name, func(t *testing.T) {
			_, ds := module.ParseModFile(token.NewFile("mod.kg", manifest("app", record)))
			if len(ds) == 0 {
				t.Fatalf("accepted %s", record)
			}
		})
	}
}

func TestNativeDeclarationsScriptAndEdit(t *testing.T) {
	for _, when := range []string{"linux", "darwin", "windows", "hosted", "bare", "arm64", "linux_arm64", "long32", "charunsigned"} {
		_, ds := module.ParseModFile(token.NewFile("mod.kg", manifest("app", `Link { library: "x", when: "`+when+`" }`)))
		if len(ds) != 0 {
			t.Fatalf("%s: %+v", when, ds)
		}
	}
	_, ds := module.ParseModFile(token.NewFile("mod.kg", manifest("app", `Native { when: "windows", include: ["../wrong"] }`)))
	if len(ds) == 0 || !strings.Contains(ds[0].Msg, "inside") {
		t.Fatalf("inactive syntax: %+v", ds)
	}
}

func TestNativeDeclarationsScriptRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "script.kg")
	source := "Toolchain { kigumi: Kigumi { version: \">=0.1\" } }\nNative { define: [\"VALUE=1\"], when: \"linux\" }\nprint 1\n"
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	mf, ok, err := module.ReadScriptManifest(path)
	if err != nil || !ok || len(mf.Native) != 1 {
		t.Fatalf("%+v %v %v", mf, ok, err)
	}
	if err := module.AppendScriptRequire(path, module.Require{Name: "example.com/lib", Version: "v1.0.0"}); err != nil {
		t.Fatal(err)
	}
	mf, ok, err = module.ReadScriptManifest(path)
	if err != nil || !ok || len(mf.Native) != 1 || len(mf.Requires) != 1 {
		t.Fatalf("%+v %v %v", mf, ok, err)
	}
}

func TestNativeConfigManifest(t *testing.T) {
	mf, ds := module.ParseModFile(token.NewFile("mod.kg", manifest("app", `
Native { config: "native/gtk.json", package: "gtk", when: "linux" }
Header { path: "wrapper.h", package: "gtk", config: "native/gtk.json", when: "linux" }
`)))
	if len(ds) != 0 || mf.Native[0].Config != "native/gtk.json" || mf.Headers[0].Config != "native/gtk.json" {
		t.Fatalf("%+v %+v", mf, ds)
	}
	for _, config := range []string{"../outside.json", "/outside.json"} {
		_, ds := module.ParseModFile(token.NewFile("mod.kg", manifest("app", `Native { config: "`+config+`" }`)))
		if len(ds) == 0 {
			t.Fatalf("accepted %q", config)
		}
	}
}
