package driver_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/module/acquire"
	"kigumi/internal/toolchain/policy"
	"kigumi/internal/toolchain/workspace"
	"kigumi/internal/toolchain/zig/store"
)

func resolvedWorkspace(t *testing.T, root string, compiler buildconfig.CompilerOptions) *workspace.Resolved {
	t.Helper()
	ctx, err := workspace.Read(filepath.Join(root, "workspace.kg"), workspace.Options{NoLocal: true, Compiler: compiler})
	if err != nil {
		t.Fatal(err)
	}
	result, err := acquire.Run(acquire.Options{Context: context.Background(), Compiler: compiler, Offline: true, Kind: module.LockKindWorkspace, Inputs: ctx.Inputs,
		Select: func(resolve module.VersionResolver) (*module.Selection, error) { return ctx.Select(compiler, resolve) }})
	if err != nil {
		t.Fatal(err)
	}
	if err := module.WriteLockStateFile(ctx.LockPath, result.State); err != nil {
		t.Fatal(err)
	}
	resolved, err := ctx.ResolveForBuild(compiler)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestWorkspaceDriverAliasAndNativeScope(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFile(t, root, "workspace.kg", []byte("Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"app\" }\nMember { path: \"lib\" }\nMember { path: \"other\" }\n"))
	writeFile(t, filepath.Join(root, "app"), "mod.kg", manifest("example.com/app", "Require { name: \"example.com/lib\", alias: \"left\", version: \"v1.0.0\" }\nRequire { name: \"example.com/lib\", alias: \"right\", version: \""+testCommit("abcdef0")+"\" }\n"))
	writeFile(t, filepath.Join(root, "app"), "main.kg", []byte("import {value as leftValue} from left\nimport {value as rightValue} from right\nprint \"${leftValue()} ${rightValue()}\"\n"))
	writeFile(t, filepath.Join(root, "lib"), "mod.kg", manifest("example.com/lib", "Source { c: \"missing.c\", package: \"unused\" }\nNative { package: \"unused\", include: [\"missing-sdk\"] }\n"))
	writeFile(t, filepath.Join(root, "lib"), "lib.kg", []byte("import {value as deep} from example.com/lib/sub\npub fn value() -> Int { deep() }\n"))
	writeFile(t, filepath.Join(root, "lib/unused"), "unused.kg", []byte("pub fn unused() -> Int { 0 }\n"))
	writeFile(t, filepath.Join(root, "lib/sub"), "sub.kg", []byte("pub fn value() -> Int { 7 }\n"))
	writeFile(t, filepath.Join(root, "other"), "mod.kg", manifest("example.com/other", "Source { c: \"absent.c\" }\nLink { library: \"absent_library\" }\n"))
	writeFile(t, filepath.Join(root, "other"), "other.kg", []byte("pub fn other() -> Int { 9 }\n"))
	compiler := testCompiler()
	compiler.CacheDir = t.TempDir()
	resolved := resolvedWorkspace(t, root, compiler)
	m, err := driver.LoadModule(filepath.Join(root, "app"), driver.LoadOptions{Compiler: compiler, Workspace: resolved, NoLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Selected) != 2 || len(m.Sources) != 0 || len(m.Links) != 0 || m.Packages["example.com/other"] != nil {
		t.Fatalf("scope: selected=%v sources=%v links=%v packages=%v", m.Selected, m.Sources, m.Links, m.Order)
	}
	for _, key := range []string{"left", "right"} {
		if p := m.Packages[key+"/sub"]; p == nil || p.Module != key || p.ImportPrefixes["example.com/lib"] != key {
			t.Fatalf("alias %s: %+v", key, p)
		}
	}
	if out, errOut, code := runModule(t, m, []string{"app"}); code != 0 || out != "7 7\n" {
		t.Fatalf("run %d %q %s", code, out, errOut)
	}
}

func TestWorkspaceDriverCacheAndReleaseIsolation(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFile(t, root, "workspace.kg", []byte("Workspace { format: \"1\" }\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nMember { path: \"app\" }\nMember { path: \"lib\" }\n"))
	app := filepath.Join(root, "app")
	lib := filepath.Join(root, "lib")
	writeFile(t, app, "mod.kg", manifest("example.com/app", "Require { name: \"example.com/lib\", version: \"v1.0.0\" }\n"))
	writeFile(t, app, "main.kg", []byte("import {value} from example.com/lib\nprint \"${value()}\"\n"))
	writeFile(t, lib, "mod.kg", manifest("example.com/lib", ""))
	writeFile(t, lib, "lib.kg", []byte("pub fn value() -> Int { 42 }\n"))
	compiler := testCompiler()
	compiler.CacheDir = t.TempDir()
	opts := driver.LoadOptions{Compiler: compiler, Workspace: resolvedWorkspace(t, root, compiler), PackageCache: t.TempDir(), DeferParse: true, UnitCheck: true}
	check := func() *driver.Module {
		t.Helper()
		m, err := driver.LoadModule(app, opts)
		if err != nil {
			t.Fatal(err)
		}
		res, err := driver.CheckUnits(m)
		if err != nil || res.HasErrors() {
			t.Fatalf("check: %v\n%s", err, res.Render())
		}
		return m
	}
	check()
	if m := check(); m.PackageCacheStats().SettledHits != 1 {
		t.Fatalf("warm settled cache: %+v", m.PackageCacheStats())
	}
	writeFile(t, lib, "lib.kg", []byte("pub fn value() -> String { \"changed\" }\n"))
	if m := check(); m.PackageCacheStats().SettledHits != 0 {
		t.Fatal("member edit reused the old settled result")
	}
	oldDigest := opts.Workspace.Digest
	writeFile(t, lib, "mod.kg", append(manifest("example.com/lib", ""), []byte("\n")...))
	opts.Workspace = resolvedWorkspace(t, root, compiler)
	if oldDigest == opts.Workspace.Digest {
		t.Fatal("member manifest did not change the graph identity")
	}
	if m := check(); m.PackageCacheStats().SettledHits != 0 {
		t.Fatal("manifest edit reused the old settled result")
	}
	opts.Policy = policy.Release()
	if _, err := driver.LoadModule(app, opts); err == nil || !strings.Contains(err.Error(), "release") {
		t.Fatalf("workspace release: %v", err)
	}
	opts.Workspace = nil
	if _, err := driver.LoadModule(app, opts); err == nil {
		t.Fatal("workspace cache hid the independent release's missing dependency")
	}
	if _, err := os.Stat(filepath.Join(app, "mod.lock.kg")); !os.IsNotExist(err) {
		t.Fatalf("member lock was written: %v", err)
	}
}

func TestWorkspaceZigPinErrorUsesWorkspaceFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeFile(t, root, "workspace.kg", []byte(`Workspace { format: "1" }
Toolchain {
    kigumi: Kigumi { version: ">=0.1" }
    zig: Zig { version: "0.17.0" }
}
Member { path: "app" }
`))
	app := filepath.Join(root, "app")
	writeFile(t, app, "mod.kg", []byte("Module {\n    name: \"example.com/app\"\n}\nToolchain {\n    kigumi: Kigumi { version: \">=0.1\" }\n    zig: Zig { version: \"0.16.0\" }\n}\n"))
	writeFile(t, app, "main.kg", []byte("print \"ok\"\n"))
	compiler := testCompiler()
	compiler.CacheDir = t.TempDir()
	compiler.Home = t.TempDir()
	compiler.PathDirs = nil
	compiler.CCompilerArgv = nil
	storeRoot, err := compiler.ZigStoreRoot("")
	if err != nil {
		t.Fatal(err)
	}
	resolved := resolvedWorkspace(t, root, compiler)
	m, err := driver.LoadModule(app, driver.LoadOptions{
		Compiler: compiler, Workspace: resolved, NoLocal: true, Offline: true, ZigHome: storeRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.ResolveZig()
	if err == nil || !strings.Contains(err.Error(), "workspace.kg") || !strings.Contains(err.Error(), "0.17.0") {
		t.Fatalf("ResolveZig error = %v, want workspace.kg and workspace pin 0.17.0", err)
	}
}

func stageWorkspaceZig(t *testing.T, storeRoot, version string) string {
	t.Helper()
	st, err := store.Stage(storeRoot, version)
	if err != nil {
		t.Fatal(err)
	}
	bin := store.BinaryPath(st.Dir)
	writeFakeZig(t, bin, version)
	if err := st.Commit(); err != nil {
		t.Fatal(err)
	}
	return store.BinaryPath(store.VersionDir(storeRoot, version))
}

func TestWorkspaceMemberZigPinPrecedence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		memberZig string
	}{
		{"workspace supplies missing member pin", ""},
		{"workspace root wins conflicting member pin", "0.16.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeFile(t, root, "workspace.kg", []byte(`Workspace { format: "1" }
Toolchain {
    kigumi: Kigumi { version: ">=0.1" }
    zig: Zig { version: "0.17.0" }
}
Member { path: "app" }
`))
			app := filepath.Join(root, "app")
			memberManifest := "Module {\n    name: \"example.com/app\"\n}\nToolchain {\n    kigumi: Kigumi { version: \">=0.1\" }\n"
			if tc.memberZig != "" {
				memberManifest += "    zig: Zig { version: \"" + tc.memberZig + "\" }\n"
			}
			memberManifest += "}\n"
			writeFile(t, app, "mod.kg", []byte(memberManifest))
			writeFile(t, app, "main.kg", []byte("print \"ok\"\n"))
			compiler := testCompiler()
			compiler.CacheDir = t.TempDir()
			compiler.Home = t.TempDir()
			compiler.PathDirs = nil
			compiler.CCompilerArgv = nil
			storeRoot, err := compiler.ZigStoreRoot("")
			if err != nil {
				t.Fatal(err)
			}
			stageWorkspaceZig(t, storeRoot, "0.16.0")
			wantPath := stageWorkspaceZig(t, storeRoot, "0.17.0")
			resolved := resolvedWorkspace(t, root, compiler)
			m, err := driver.LoadModule(app, driver.LoadOptions{
				Compiler: compiler, Workspace: resolved, NoLocal: true, Offline: true, ZigHome: storeRoot,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := m.Manifest.ZigVersion(); got != "0.17.0" {
				t.Fatalf("effective zig pin = %q, want workspace pin 0.17.0", got)
			}
			path, err := m.ResolveZig()
			if err != nil || path != wantPath {
				t.Fatalf("ResolveZig = %q, %v; want %q", path, err, wantPath)
			}
		})
	}
}
