package lsp

import (
	"path/filepath"
	"strconv"
	"testing"

	"go.lsp.dev/uri"
	"kigumi/internal/compiler/sem"
)

// Editing a file re-checks the module against the std unit built for the first analysis.
func TestEditsReuseTheStdUnit(t *testing.T) {
	root := writeModule(t, map[string]string{
		"mod.kg":  "Module {\n    name: \"app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"main.kg": "fn main() {\n    print \"1\"\n}\n",
	})
	s, ctx, _ := startServer(t, root, 0)
	u := uri.File(filepath.Join(root, "main.kg"))
	openDoc(s, ctx, u, 1, "fn main() {\n    print \"1\"\n}\n")
	s.WaitIdle()
	_, builds := sem.StdUnitStats()
	built := s.Counters().Built
	for v := int32(2); v < 7; v++ {
		editDoc(s, ctx, u, v, "fn main() {\n    print \""+strconv.Itoa(int(v))+"\"\n}\n")
		s.WaitIdle()
	}
	if s.Counters().Built-built < 3 {
		t.Fatalf("the edits did not trigger analyses (%d)", s.Counters().Built-built)
	}
	if _, after := sem.StdUnitStats(); after != builds {
		t.Fatalf("each edit built a std unit again: %d new builds", after-builds)
	}
}
