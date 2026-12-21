package driver

import (
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestDeclChunkAtFollowsJoinedLines(t *testing.T) {
	t.Parallel()
	chunks := []replDeclChunk{
		{src: "fn a() {\n}\n", origin: "prelude"},
		{src: "fn b() {}", origin: "cell 1"},
		{src: "fn c() {\n    1\n}", origin: "cell 2"},
	}
	joined := joinDeclChunks(chunks)
	for line, want := range map[int]string{1: "prelude", 3: "prelude", 4: "cell 1", 5: "cell 2", 7: "cell 2"} {
		c, ok := declChunkAt(chunks, line)
		if !ok || c.origin != want {
			t.Errorf("line %d: %q %v, want %q in\n%s", line, c.origin, ok, want, joined)
		}
	}
	if _, ok := declChunkAt(chunks, 8); ok {
		t.Error("line past the declarations matched a chunk")
	}
}

func TestReplNeedsShellUsesSyntax(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      bool
	}{
		{"array push", "xs.push(1)", false},
		{"string text", `let s = "sh( shell Plan"`, false},
		{"comment text", "// sh( shell Plan\nlet x = 1", false},
		{"sh call", "sh()", true},
		{"shell literal", `$"true"`, true},
		{"qualified shell", "shell.planNew()", true},
		{"shell import", "import shell from std/shell", true},
		{"plan import", "import {Plan} from std/shell", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := syntax.Parse(token.NewFile("cell.kg", []byte(tc.src)))
			if got := replNeedsShell(tree); got != tc.want {
				t.Errorf("replNeedsShell(%q) = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}
