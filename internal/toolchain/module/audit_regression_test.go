package module_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/module"
)

const auditExtraToolchain = "Toolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"

func auditExtraWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVersionRequestRejectsMalformedMetadata(t *testing.T) {
	for _, text := range []string{"v1.2.3+", "v1.2.3+bad..id", "^1.2.3+bad_", "v1.2.3+bad!"} {
		t.Run(text, func(t *testing.T) {
			if _, err := module.ParseVersionRequest(text); err == nil {
				t.Errorf("malformed metadata accepted for %q", text)
			}
		})
	}
	for _, text := range []string{"v1.2.3+build.1", "^1.2.3+build.1", "1.2.x"} {
		if err := module.ValidateVersionRequest(text); err != nil {
			t.Errorf("valid %q: %v", text, err)
		}
	}
}

func TestRenameDecodesEscapedManifestNames(t *testing.T) {
	for _, name := range []string{`github.com/acme/app`, `github.com/acme/\x61pp`, `github.com/acme/\u{61}pp`} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			auditExtraWrite(t, filepath.Join(root, "mod.kg"), "Module { name: \""+name+"\" }\n"+auditExtraToolchain)
			auditExtraWrite(t, filepath.Join(root, "main.kg"), "import lib from github.com/acme/app/lib\nprint \"${lib.value()}\"\n")
			mf, _, err := module.ReadModFile(root)
			if err != nil || mf.Name != "github.com/acme/app" {
				t.Fatalf("before: %q, %v", mf.Name, err)
			}
			if _, _, err := module.RenameModule(root, "github.com/acme/app", "github.com/acme/next"); err != nil {
				t.Fatal(err)
			}
			mf, _, err = module.ReadModFile(root)
			if err != nil || mf.Name != "github.com/acme/next" {
				t.Errorf("rename succeeded but name=%q err=%v", mf.Name, err)
			}
		})
	}
}

func TestRenameRejectsSymlinkManifestBeforeChangingSources(t *testing.T) {
	root := t.TempDir()
	stored := filepath.Join(root, "stored-manifest")
	auditExtraWrite(t, stored, "Module { name: \"github.com/acme/app\" }\n"+auditExtraToolchain)
	if err := os.Symlink(stored, filepath.Join(root, "mod.kg")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "a.kg")
	source := "import lib from github.com/acme/app/lib\nprint \"${lib.value()}\"\n"
	auditExtraWrite(t, path, source)
	if _, _, err := module.RenameModule(root, "github.com/acme/app", "github.com/acme/next"); err == nil {
		t.Fatal("symlink manifest should be refused")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != source {
		t.Errorf("failed rename changed a.kg: %s", after)
	}
}

func TestRenameUpdatesRealLocalManifestThroughSymlinkRoot(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real", "project")
	alias := filepath.Join(root, "alias", "project")
	auditExtraWrite(t, filepath.Join(real, "mod.kg"), "Module { name: \"github.com/acme/app\" }\n"+auditExtraToolchain)
	localText := "Replace { name: \"github.com/acme/app\", path: \"project\" }\n"
	realLocal := filepath.Join(root, "real", "mod.local.kg")
	aliasLocal := filepath.Join(root, "alias", "mod.local.kg")
	auditExtraWrite(t, realLocal, localText)
	auditExtraWrite(t, aliasLocal, localText)
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	lc, err := module.ReadLocal(buildconfig.CompilerOptions{}, alias)
	if err != nil || lc.File != realLocal {
		t.Fatalf("ReadLocal=%s, %v", lc.File, err)
	}
	if _, _, err := module.RenameModule(alias, "github.com/acme/app", "github.com/acme/next"); err != nil {
		t.Fatal(err)
	}
	afterReal, _ := os.ReadFile(realLocal)
	afterAlias, _ := os.ReadFile(aliasLocal)
	if !strings.Contains(string(afterReal), "github.com/acme/next") || string(afterAlias) != localText {
		t.Errorf("updated wrong local file: real=%s lexical=%s", afterReal, afterAlias)
	}
}

func TestRenameUsesEffectiveDependencyKeys(t *testing.T) {
	for _, tc := range []struct {
		name          string
		old, next     string
		wantSelf      string
		wantRequire   string
		wantDependent string
	}{
		{
			name: "self-rename-keeps-aliased-dependency-real-name",
			old:  "app", next: "next",
			wantSelf:      "import {one} from next/sub",
			wantRequire:   `name: "app/sub"`,
			wantDependent: "import {two} from dep",
		},
		{
			name: "dependency-rename-keeps-alias-and-own-import",
			old:  "app/sub", next: "moved/sub",
			wantSelf:      "import {one} from app/sub",
			wantRequire:   `name: "moved/sub"`,
			wantDependent: "import {two} from dep",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			auditExtraWrite(t, filepath.Join(root, "mod.kg"), "Module { name: \"app\" }\n"+auditExtraToolchain+
				"Require {\n    name: \"app/sub\"\n    version: \"v1.0.0\"\n    alias: \"dep\"\n}\n")
			auditExtraWrite(t, filepath.Join(root, "main.kg"), "import {one} from app/sub\nimport {two} from dep\nprint \"${one()} ${two()}\"\n")
			if _, _, err := module.RenameModule(root, tc.old, tc.next); err != nil {
				t.Fatal(err)
			}
			mf, _ := os.ReadFile(filepath.Join(root, "mod.kg"))
			main, _ := os.ReadFile(filepath.Join(root, "main.kg"))
			if !strings.Contains(string(mf), tc.wantRequire) || !strings.Contains(string(mf), `alias: "dep"`) {
				t.Fatalf("manifest = %s", mf)
			}
			if !strings.Contains(string(main), tc.wantSelf) || !strings.Contains(string(main), tc.wantDependent) {
				t.Fatalf("source = %s", main)
			}
		})
	}
}
