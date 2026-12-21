package lsp

import (
	"strings"
	"testing"

	"go.lsp.dev/protocol"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestAutoImportExistingSelectionRanges(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{
			"compact",
			"import {sqrt} from std/math\nlet x = sqrt(4.0)\n",
			"import {floor, sqrt} from std/math\nlet x = sqrt(4.0)\n",
		},
		{
			"trailing_space",
			"import {sqrt } from std/math\nlet x = sqrt(4.0)\n",
			"import {floor, sqrt} from std/math\nlet x = sqrt(4.0)\n",
		},
		{
			"header",
			"#!/usr/bin/env kigumi\n// header\nimport {sqrt} from std/math\nlet x = sqrt(4.0)\n",
			"#!/usr/bin/env kigumi\n// header\nimport {floor, sqrt} from std/math\nlet x = sqrt(4.0)\n",
		},
		{
			"alias",
			"import {sqrt as root} from std/math\nlet x = root(4.0)\n",
			"import {floor, sqrt as root} from std/math\nlet x = root(4.0)\n",
		},
		{
			"multiline_comment",
			"import {\n    sqrt, // keep\n} from std/math\nlet x = sqrt(4.0)\n",
			"import {floor, \n    sqrt, // keep\n} from std/math\nlet x = sqrt(4.0)\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := syntax.Parse(token.NewFile("main.kg", []byte(tc.src)))
			if tree.HasErrors() {
				t.Fatalf("fixture does not parse: %s", tc.src)
			}
			edit := importEdit(tree, "std/math", "floor")
			got := applyEdits(t, tc.src, []protocol.TextEdit{edit})
			if got != tc.want {
				t.Fatalf("edit = %q, want %q", got, tc.want)
			}
			if strings.Contains(got, "import {floor, \n") && !strings.Contains(got, "// keep") {
				t.Fatalf("comment was lost: %q", got)
			}
			if parsed := syntax.Parse(token.NewFile("main.kg", []byte(got))); parsed.HasErrors() {
				t.Fatalf("edited source does not parse: %q", got)
			}
		})
	}
}
