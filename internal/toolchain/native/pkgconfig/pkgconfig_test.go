package pkgconfig

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func testOptions() Options {
	return Options{LookPath: exec.LookPath, Abs: filepath.Abs, LookupEnv: os.LookupEnv}
}

func TestPkgConfigWords(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{`-I/sdk\ path -DNAME='"hello world"' -pthread`, []string{"-I/sdk path", `-DNAME="hello world"`, "-pthread"}},
		{`-I"/sdk path" "" '-DVALUE=$HOME' -DQUOTE=\"ok\"`, []string{"-I/sdk path", "", "-DVALUE=$HOME", `-DQUOTE="ok"`}},
	} {
		got, err := words(tc.raw)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q: %q %v", tc.raw, got, err)
		}
	}
	for _, raw := range []string{`-I'bad`, `-Ibad\`, `"bad`} {
		if _, err := words(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}

func TestPkgConfigWordsPreservesByteEscapes(t *testing.T) {
	raw := "-I/tmp/caf\\\xc3\\\xa9/include -I/tmp/nb\\\xc2\\\xa0dir -I/tmp/raw\u00a0dir"
	want := []string{"-I/tmp/café/include", "-I/tmp/nb\u00a0dir", "-I/tmp/raw\u00a0dir"}
	got, err := words(raw)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%q: %q %v, want %q", raw, got, err, want)
	}
}

func TestPkgConfigFlags(t *testing.T) {
	flags := []string{"-L/sdk path/lib", "-Wl,--no-as-needed", "-la", "-lb", "-la", "-Wl,--as-needed", "-Wl,-rpath,/sdk path/lib"}
	parsed, err := Flags(flags, true)
	if err != nil || !reflect.DeepEqual(parsed.Libraries, []string{"a", "b", "a"}) || parsed.Search[0] != "/sdk path/lib" {
		t.Fatalf("%+v %v", parsed, err)
	}
	parsed, err = Flags([]string{"-isystem", "/sdk path/include", "--sysroot=/sdk", `-DNAME="hello world"`, "-pthread", "-fPIC", "-mfpmath=sse", "-msse2"}, false)
	if err != nil || parsed.Include[0] != "/sdk path/include" || parsed.Sysroot != "/sdk" {
		t.Fatalf("%+v %v", parsed, err)
	}
	for _, flags := range [][]string{{"-I"}, {"-Irelative"}, {"-D1bad=2"}, {"@flags"}, {"--config=/secret"}, {"-Wl,--version-script=/map"}, {"-Wl,-rpath,/x,--evil"}, {"-l../../x"}, {"-Xlinker", "--script=/map"}} {
		if _, err := Flags(flags, true); err == nil {
			t.Fatalf("accepted %q", flags)
		}
	}
}

func TestPkgConfigDiscovery(t *testing.T) {
	program, err := exec.LookPath("pkg-config")
	if err != nil {
		t.Skip("pkg-config unavailable")
	}
	root := t.TempDir()
	pcdir := filepath.Join(root, "pc files")
	if err := os.MkdirAll(pcdir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(pcdir, name+".pc"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	escaped := strings.ReplaceAll(root, " ", `\ `)
	write("chino-private", "Name: private\nDescription: private dependency\nVersion: 2.0\nCflags: -DPRIVATE=2\nLibs: -lprivate\n")
	write("chino-child", "Name: child\nDescription: dependency\nVersion: 1.1\nCflags: -DCHILD=3\nLibs: -lchild\n")
	write("chino-parent", "Name: parent\nDescription: discovery test\nVersion: 1.0\nRequires: chino-child >= 1.0\nRequires.private: chino-private\nCflags: -I"+escaped+"/sdk\\ path -DNAME='\"hello world\"'\nLibs: -L"+escaped+"/lib\\ path -lparent\n")
	t.Setenv("PKG_CONFIG_LIBDIR", pcdir)
	t.Setenv("PKG_CONFIG_PATH", "")
	t.Setenv("KIGUMI_CFLAGS", "-DUNRECORDED=1")
	r, err := Discover(context.Background(), testOptions(), program, []string{"chino-parent"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Packages) != 3 || r.Tool.Digest == "" || r.ToolVersion == "" || r.Environment["PKG_CONFIG_LIBDIR"] != pcdir {
		t.Fatalf("%+v", r)
	}
	if !reflect.DeepEqual(r.LDFlags, []string{"-L" + root + "/lib path", "-lparent", "-lchild"}) {
		t.Fatalf("%q", r.LDFlags)
	}
	if !contains(r.CFlags, "-I"+root+"/sdk path") || !contains(r.CFlags, `-DNAME="hello world"`) || !contains(r.CFlags, "-DPRIVATE=2") || contains(r.CFlags, "-DUNRECORDED=1") {
		t.Fatalf("%q", r.CFlags)
	}
	raw, _ := json.Marshal(r)
	if _, err := Decode(raw); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Record){
		func(record *Record) { record.Tool.Digest = strings.Repeat("x", 64) },
		func(record *Record) { record.Tool.Path = "relative" },
		func(record *Record) { record.ToolVersion = "" },
		func(record *Record) { record.Packages[0].Digest = strings.Repeat("g", 64) },
		func(record *Record) { record.Environment["SECRET"] = "unrecorded" },
	} {
		var invalid Record
		if err := json.Unmarshal(raw, &invalid); err != nil {
			t.Fatal(err)
		}
		change(&invalid)
		bad, _ := json.Marshal(invalid)
		if _, err := Decode(bad); err == nil {
			t.Fatalf("accepted corrupt metadata %s", bad)
		}
	}
	static, err := Discover(context.Background(), testOptions(), program, []string{"chino-parent"}, true)
	if err != nil || !contains(static.LDFlags, "-lprivate") {
		t.Fatalf("%+v %v", static, err)
	}
	write("chino-child", "Name: child\nDescription: changed dependency\nVersion: 1.2\nCflags: -DCHILD=4\nLibs: -lchild\n")
	if err := r.Verify(); err == nil || !strings.Contains(err.Error(), "changed or is missing") {
		t.Fatalf("stale .pc: %v", err)
	}
	if _, err := Discover(context.Background(), testOptions(), program, []string{"chino-missing"}, false); err == nil || !strings.Contains(err.Error(), "chino-missing") {
		t.Fatalf("missing package: %v", err)
	}
	if _, err := Discover(context.Background(), testOptions(), program, []string{"--libs"}, false); err == nil {
		t.Fatal("accepted option as package")
	}
}

func TestPkgConfigDiscoveryNonASCII(t *testing.T) {
	program, err := exec.LookPath("pkg-config")
	if err != nil {
		t.Skip("pkg-config unavailable")
	}
	root := t.TempDir()
	sdk := filepath.Join(root, "sdk café\u00a0path")
	pcdir := filepath.Join(root, "pc files")
	if err := os.MkdirAll(pcdir, 0o755); err != nil {
		t.Fatal(err)
	}
	escaped := strings.ReplaceAll(filepath.ToSlash(sdk), " ", `\ `)
	pc := "Name: unicode\nDescription: non-ASCII path\nVersion: 1.0\nCflags: -I" + escaped + "/include\nLibs: -L" + escaped + "/lib\n"
	if err := os.WriteFile(filepath.Join(pcdir, "unicode.pc"), []byte(pc), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PKG_CONFIG_LIBDIR", pcdir)
	t.Setenv("PKG_CONFIG_PATH", "")
	r, err := Discover(context.Background(), testOptions(), program, []string{"unicode"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(r.CFlags, "-I"+sdk+"/include") || !contains(r.LDFlags, "-L"+sdk+"/lib") {
		t.Fatalf("cflags=%q ldflags=%q", r.CFlags, r.LDFlags)
	}
	if len(r.Packages) != 1 || r.Packages[0].Path != filepath.Join(pcdir, "unicode.pc") {
		t.Fatalf("packages=%+v", r.Packages)
	}
}

func TestPkgConfigDiscoveryProvides(t *testing.T) {
	program, err := exec.LookPath("pkg-config")
	if err != nil {
		t.Skip("pkg-config unavailable")
	}
	about, err := exec.Command(program, "--about").CombinedOutput()
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(about)), "pkgconf ") {
		t.Skip("pkg-config does not implement pkgconf Provides")
	}
	root := t.TempDir()
	pcdir := filepath.Join(root, "pc")
	if err := os.MkdirAll(pcdir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(pcdir, name+".pc"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("provider", "Name: provider\nDescription: provider\nVersion: 1.0\nProvides: virtualapi = 1.0\nCflags: -DPROVIDER=1\nLibs: -lprovider\n")
	write("consumer", "Name: consumer\nDescription: consumer\nVersion: 1.0\nRequires: virtualapi\nCflags: -DCONSUMER=1\nLibs: -lconsumer\n")
	t.Setenv("PKG_CONFIG_LIBDIR", pcdir)
	t.Setenv("PKG_CONFIG_PATH", "")
	providerPath := filepath.Join(pcdir, "provider.pc")
	providerDigest, err := Digest(providerPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, names := range [][]string{{"provider"}, {"virtualapi"}, {"provider", "virtualapi"}, {"consumer"}} {
		r, err := Discover(context.Background(), testOptions(), program, names, false)
		if err != nil {
			t.Fatalf("%v: %v", names, err)
		}
		virtual := false
		for _, p := range r.Packages {
			if p.Name == "virtualapi" {
				virtual = true
				if p.Path != providerPath || p.Digest != providerDigest {
					t.Fatalf("%v: virtual package %+v", names, p)
				}
			}
		}
		if names[0] == "virtualapi" || names[0] == "consumer" || len(names) > 1 {
			if !virtual {
				t.Fatalf("%v: missing virtual package %+v", names, r.Packages)
			}
		}
	}
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func TestPkgConfigSchemaRejectsUnsupportedVersions(t *testing.T) {
	for _, raw := range []string{`{"schemaVersion":2}`, `{"schemaVersion":1,"unknown":true}`, `{"schemaVersion":1} {}`} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
