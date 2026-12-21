package driver

import (
	"strings"
	"testing"

	"kigumi/internal/toolchain/module"
)

func TestUnusedReplaceHintsUseStableSelectedKeys(t *testing.T) {
	m := &Module{
		Selected: map[string]module.Require{
			"example.com/dep": {Name: "example.com/dep", Version: "v1.0.0"},
			"other":           {Name: "example.com/other", Version: "v1.0.0"},
		},
		local: module.Local{
			Replaces:   map[string]string{"example.com/Dep": "/a", "example.com/zzz": "/b", "example.com/DEP": "/c"},
			Provenance: map[string]string{"example.com/Dep": "mod.local.kg:1", "example.com/zzz": "mod.local.kg:2", "example.com/DEP": "mod.local.kg:3"},
		},
	}
	m.checkUnusedReplace()
	if len(m.UnusedReplaces) != 3 {
		t.Fatalf("warnings = %+v", m.UnusedReplaces)
	}
	want := []string{
		"Replace example.com/DEP (mod.local.kg:3) names a module nothing in the dependency graph requires; did you mean \"example.com/dep\"?",
		"Replace example.com/Dep (mod.local.kg:1) names a module nothing in the dependency graph requires; did you mean \"example.com/dep\"?",
		"Replace example.com/zzz (mod.local.kg:2) names a module nothing in the dependency graph requires",
	}
	for i, v := range m.UnusedReplaces {
		if !strings.Contains(v.Subject, want[i]) {
			t.Errorf("warning %d = %q, want %q", i, v.Subject, want[i])
		}
	}
}
