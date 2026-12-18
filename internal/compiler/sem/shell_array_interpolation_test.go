package sem_test

import (
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/devkit/semfixture"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/contract/schema"
)

func TestShellArrayInterpolationTypes(t *testing.T) {
	for _, tc := range []struct{ name, declaration, literal, code string }{
		{"standalone", `let args = Array.of("a", "b")`, `$"tool ${args}"`, ""},
		{"alias", `type Args = alias Array[String]
let args: Args = Array.of("a")`, `$"${args}"`, ""},
		{"empty", `let args = Array.empty[String]()`, `$"tool ${args} tail"`, ""},
		{"quoted", `let args = Array.of("a")`, `$"tool \"${args}\""`, "E619"},
		{"prefix", `let args = Array.of("a")`, `$"tool pre${args}"`, "E619"},
		{"suffix", `let args = Array.of("a")`, `$"tool ${args}post"`, "E619"},
		{"adjacent_holes", `let args = Array.of("a")`, `$"tool ${args}${1}"`, "E619"},
		{"empty_double_quote", `let args = Array.of("a")`, `$"tool ${args}\"\""`, "E619"},
		{"empty_single_quote", `let args = Array.of("a")`, `$"tool ''${args}"`, "E619"},
		{"redirect", `let args = Array.of("a")`, `$"tool > ${args}"`, "E619"},
		{"integer_array", `let args = Array.of(1, 2)`, `$"tool ${args}"`, "E408"},
		{"fixed_array", `let args = ["a", "b"]`, `$"tool ${args}"`, "E408"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "import shell from std/shell\n" + tc.declaration + "\nlet plan = " + tc.literal + "\nprint \"${shell.stages(&plan).len()}\"\n"
			entry := syntax.Parse(token.NewFile("main/main.kg", []byte(src)))
			main := &sem.Package{Path: "main", Entry: entry, Files: []*syntax.Tree{entry}}
			res := sem.CheckWith(&sem.Module{Packages: append(semfixture.LoadStd(t, "../../../std"), main)}, schema.GenerateDerive)
			if tc.code == "" {
				if res.HasErrors() {
					t.Fatal(res.Render())
				}
			} else if out := res.Render(); strings.Count(out, "error[") != 1 || !strings.Contains(out, "error["+tc.code+"]") || !strings.Contains(out, "help:") {
				t.Fatalf("want %s and a help line:\n%s", tc.code, out)
			}
		})
	}
}
