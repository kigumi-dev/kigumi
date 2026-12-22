package module_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/sri"
)

const modHead = "Module {\n    name: \"%s\"\n}\n\nToolchain {\n    kigumi: Kigumi {\n        version: \">=0.1\"\n    }\n}\n"

func manifest(name, rest string) []byte {
	return []byte(strings.Replace(modHead, "%s", name, 1) + rest)
}

func TestParseModFile(t *testing.T) {
	src := "Module { name: \"github.com/acme/app\" }\n\nToolchain {\n    kigumi: Kigumi {\n        version: \">=0.1\"\n    }\n}\n\nRequire {\n    name: \"github.com/acme/greet\"\n    version: \"v0.1.0\"\n}\nLink { library: \"m\" }\nSource { c: \"bridge/x.c\" }\nHeader { path: \"vendor/x.h\", package: \"x\" }\n"
	mf, ds := module.ParseModFile(token.NewFile("mod.kg", []byte(src)))
	if len(ds) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", ds)
	}
	if mf.Name != "github.com/acme/app" || mf.Toolchain.Kigumi.Version != ">=0.1" || len(mf.Requires) != 1 || mf.Requires[0] != (module.Require{Name: "github.com/acme/greet", Version: "v0.1.0"}) || len(mf.Links) != 1 || mf.Sources[0] != (module.NativeSource{Path: "bridge/x.c"}) || !reflect.DeepEqual(mf.Headers[0], module.HeaderImport{Path: "vendor/x.h", Package: "x"}) {
		t.Fatalf("parsed %+v", mf)
	}
	if mf.Toolchain.Zig.Version != "" {
		t.Fatalf("zig is optional and was not given: %+v", mf)
	}
	withTool := func(rest string) string { return string(manifest("a", rest)) }
	withName := func(name string) string { return string(manifest(name, "")) }
	bad := map[string]string{
		"Module { name: \"a\" }\n": "needs a Toolchain record",
		"Module { name: \"a\" }\nToolchain { kigumi: Kigumi { version: \">=9.0\" } }\n":         "needs kigumi >=9.0",
		"Module { name: \"a\" }\nToolchain { kigumi: Kigumi { version: \"not-a-version\" } }\n": "version range",
		"Require { name: \"x\", version: \"v1.0.0\" }\n":                                        "needs a Module record",
		withTool(`Replace { name: "x", path: "y" }`):                                            "belongs in mod.local.kg",
		withTool(`Link { library: "/usr/lib/x" }`):                                              "must be names, not paths",
		withTool(`Link { search: "../elsewhere" }`):                                             "inside the module",
		withTool(`Source { c: "/abs/x.c" }`):                                                    "stay inside the module",
		withTool(`Source { c: "x.c", asm: "y.s" }`):                                             "exactly one of",
		withTool(`Header { path: "x.h" }`):                                                      "needs both",
		withTool(`Header { path: "/abs/x.h", package: "x" }`):                                   "file inside the module",
		withTool(`Header { path: "x.h", package: "1x" }`):                                       "look like an identifier",
		withName("a/../b"): "has a `..` segment",
		withName("a//b"):   "empty path segment",
		withName("a b"):    "may only use letters",
		withTool("Require { name: \"x\", version: \"v1.0.0-01\" }\n"): "leading zero",
		withTool("Require { name: \"x@y\", version: \"v1.0.0\" }\n"):  "may only use letters",
		withTool("Dep { name: \"x\" }\n"):                             "unknown record Dep",
		withTool("Zig { version: \"0.17.0\" }\n"):                     "unknown record Zig",
		"Module { name: 3 }\n":                                        "plain string literal",
		"let x = 1\n":                                                 "expected a record",
	}
	for src, want := range bad {
		_, ds := module.ParseModFile(token.NewFile("mod.kg", []byte(src)))
		found := false
		for _, d := range ds {
			found = found || strings.Contains(d.Msg, want)
		}
		if !found {
			t.Errorf("%q: want %q, got %+v", src, want, ds)
		}
	}
}

func TestOldModuleKigumiHelp(t *testing.T) {
	_, ds := module.ParseModFile(token.NewFile("mod.kg", []byte("Module { name: \"a\", kigumi: \"0.1\" }\n")))
	for _, d := range ds {
		if !strings.Contains(d.Msg, "Module has no field kigumi") {
			continue
		}
		if len(d.Help) != 1 || !strings.Contains(d.Help[0], "Toolchain { kigumi: Kigumi { version:") {
			t.Fatalf("old manifest help = %q", d.Help)
		}
		return
	}
	t.Fatalf("missing old manifest diagnostic: %+v", ds)
}

func TestParseModFileZig(t *testing.T) {
	nested := "Module { name: \"a\" }\n\nToolchain {\n    kigumi: Kigumi { version: \">=0.1\" }\n    zig: Zig { version: \"0.17.0\" }\n}\n"
	mf, ds := module.ParseModFile(token.NewFile("mod.kg", []byte(nested)))
	if len(ds) != 0 || mf.Toolchain.Zig.Version != "0.17.0" {
		t.Fatalf("nested zig pin: mf=%+v ds=%+v", mf, ds)
	}
	bad := "Module { name: \"a\" }\n\nToolchain {\n    kigumi: Kigumi { version: \">=0.1\" }\n    zig: Zig { version: \"not-a-version\" }\n}\n"
	_, ds = module.ParseModFile(token.NewFile("mod.kg", []byte(bad)))
	found := false
	for _, d := range ds {
		found = found || strings.Contains(d.Msg, "<major>.<minor>.<patch>")
	}
	if !found {
		t.Errorf("a malformed zig pin should be rejected, got %+v", ds)
	}
}

func TestToolchainRecordValidation(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			"missing kigumi",
			"Module { name: \"a\" }\nToolchain { zig: Zig { version: \"0.17.0\" } }\n",
			"Toolchain needs `kigumi: Kigumi { version: ... }`",
		},
		{
			"missing kigumi version",
			"Module { name: \"a\" }\nToolchain { kigumi: Kigumi { } }\n",
			"needs a `version` constraint",
		},
		{
			"malformed kigumi version",
			"Module { name: \"a\" }\nToolchain { kigumi: Kigumi { version: \"^\" } }\n",
			"version range",
		},
		{
			"missing zig version",
			"Module { name: \"a\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" }, zig: Zig { } }\n",
			"Toolchain.zig needs a `version`",
		},
		{
			"unknown toolchain field",
			"Module { name: \"a\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" }, extra: \"x\" }\n",
			"Toolchain has no field extra",
		},
		{
			"duplicate toolchain",
			"Module { name: \"a\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
			"only one Toolchain record",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, ds := module.ParseModFile(token.NewFile("mod.kg", []byte(tc.src)))
			for _, d := range ds {
				if strings.Contains(d.Msg, tc.want) {
					return
				}
			}
			t.Fatalf("want diagnostic containing %q, got %+v", tc.want, ds)
		})
	}
}

func TestToolchainSourceValidation(t *testing.T) {
	validCommit := lockCommit('a')
	withSource := func(body string) string {
		return "Module { name: \"a\" }\n\nToolchain {\n    kigumi: Kigumi {\n        version: \">=0.1\"\n        source: Source { " + body + " }\n    }\n}\n"
	}
	good := []struct {
		name string
		body string
	}{
		{"tag", `repo: "github.com/kigumi-dev/kigumi", tag: "v0.1.0"`},
		{"commit SRI", `repo: "github.com/kigumi-dev/kigumi", commit: "` + validCommit + `"`},
	}
	for _, tc := range good {
		t.Run(tc.name, func(t *testing.T) {
			mf, ds := module.ParseModFile(token.NewFile("mod.kg", []byte(withSource(tc.body))))
			if len(ds) != 0 {
				t.Fatalf("unexpected diagnostics: %+v", ds)
			}
			src := mf.Toolchain.Kigumi.Source
			if src == nil || src.Repo != "github.com/kigumi-dev/kigumi" {
				t.Fatalf("source = %+v", src)
			}
			if tc.name == "tag" && (src.Tag != "v0.1.0" || src.Commit != "") {
				t.Fatalf("tag source = %+v", src)
			}
			if tc.name == "commit SRI" {
				commit, ok, err := mf.SourceCommit()
				if err != nil || !ok || commit.String() != validCommit {
					t.Fatalf("SourceCommit = %v %v %v, want %s", commit, ok, err, validCommit)
				}
			}
		})
	}
	bad := []struct {
		name string
		body string
		want string
	}{
		{"missing repo", `tag: "v0.1.0"`, "Toolchain source needs a `repo`"},
		{"repo URL", `repo: "https://github.com/kigumi-dev/kigumi", tag: "v0.1.0"`, "must be a bare `host/owner/repo`"},
		{"repo .git", `repo: "github.com/kigumi-dev/kigumi.git", tag: "v0.1.0"`, "must be a bare `host/owner/repo`"},
		{"tag and commit", `repo: "github.com/kigumi-dev/kigumi", tag: "v0.1.0", commit: "` + validCommit + `"`, "either `tag` or `commit`, not both"},
		{"neither selector", `repo: "github.com/kigumi-dev/kigumi"`, "needs a `tag` or `commit`"},
		{"bad tag", `repo: "github.com/kigumi-dev/kigumi", tag: "-bad"`, "not a valid git tag name"},
		{"tag traversal", `repo: "github.com/kigumi-dev/kigumi", tag: "v1..2"`, "not a valid git tag name"},
		{"old colon commit", `repo: "github.com/kigumi-dev/kigumi", commit: "sha1:` + strings.Repeat("a", 40) + `"`, "Toolchain source commit"},
		{"malformed SRI commit", `repo: "github.com/kigumi-dev/kigumi", commit: "sha1-not!valid"`, "Toolchain source commit"},
		{"short SRI commit", `repo: "github.com/kigumi-dev/kigumi", commit: "` + lockCommit('b')[:10] + `"`, "Toolchain source commit"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			_, ds := module.ParseModFile(token.NewFile("mod.kg", []byte(withSource(tc.body))))
			for _, d := range ds {
				if strings.Contains(d.Msg, tc.want) {
					return
				}
			}
			t.Fatalf("want diagnostic containing %q, got %+v", tc.want, ds)
		})
	}
}

func TestToolchainCompatibility(t *testing.T) {
	src := "Module { name: \"a\" }\n\nToolchain {\n    kigumi: Kigumi { version: \">=9.0\" }\n}\n"
	_, ds := module.ParseModFile(token.NewFile("mod.kg", []byte(src)))
	found := false
	for _, d := range ds {
		if strings.Contains(d.Msg, "needs kigumi >=9.0") && strings.Contains(d.Msg, "this toolchain is") {
			if d.Severity != diag.Warning {
				t.Fatalf("compatibility mismatch severity = %v, want warning", d.Severity)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("compatibility mismatch not reported: %+v", ds)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, module.ManifestName), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := module.ReadModFile(root); err != nil || !ok {
		t.Fatalf("ReadModFile rejected a warning-only mismatch: ok=%v err=%v", ok, err)
	}
}

func TestRepoOf(t *testing.T) {
	cases := []struct{ name, url, wantURL, wantSub string }{
		{"github.com/kigumilang/exp/sgx", "", "https://github.com/kigumilang/exp.git", "sgx"},
		{"github.com/hayao0819/greet", "", "https://github.com/hayao0819/greet.git", ""},
		{"example.com/team/mono.git/tools", "", "https://example.com/team/mono.git", "tools"},
		{"example.com/team/mono.git/tools", "ssh://git@example.com/team/mono.git", "ssh://git@example.com/team/mono.git", "tools"},
		{"github.com/kigumilang/exp/sgx", "/tmp/checkouts/github.com/kigumilang/exp", "/tmp/checkouts/github.com/kigumilang/exp", "sgx"},
		{"greet", "/tmp/greet.git", "/tmp/greet.git", ""},
	}
	for _, c := range cases {
		url, sub, ok := module.RepoOf(module.Require{Name: c.name, URL: c.url})
		if !ok || url != c.wantURL || sub != c.wantSub {
			t.Errorf("%s (%s): got %q %q %v, want %q %q", c.name, c.url, url, sub, ok, c.wantURL, c.wantSub)
		}
	}
	if _, _, ok := module.RepoOf(module.Require{Name: "greet"}); ok {
		t.Error("a short name has no derivable repo")
	}
	if module.TagOf("sgx", "v0.1.0") != "sgx/v0.1.0" || module.TagOf("", "v1.0.0") != "v1.0.0" || !module.IsCommitHash(mustSRI(t, sri.SHA1, strings.Repeat("a", 40))) || module.IsCommitHash("3f2c9a1") || module.IsCommitHash("v0.1.0") {
		t.Error("tag or hash rules")
	}
	sha256Id := mustSRI(t, sri.SHA256, strings.Repeat("ab", 32))
	if !module.IsCommitHash(sha256Id) {
		t.Error("a full sha256 SRI object id should read as a commit, not a tag")
	}
}

// TestTagCommit checks the lock's SRI commit id.
func TestTagCommit(t *testing.T) {
	sha1Id := strings.Repeat("a", 40)
	sha256Id := strings.Repeat("b", 64)
	if got, want := module.TagCommit(sha1Id), mustSRI(t, sri.SHA1, sha1Id); got != want {
		t.Errorf("TagCommit(sha1) = %q, want %q", got, want)
	}
	if got, want := module.TagCommit(sha256Id), mustSRI(t, sri.SHA256, sha256Id); got != want {
		t.Errorf("TagCommit(sha256) = %q, want %q", got, want)
	}
}
