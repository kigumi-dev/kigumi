package driver_test

import (
	"strings"
	"testing"
)

func TestReplAliasImportTypeRoundTrip(t *testing.T) {
	for _, tc := range []struct{ name, imp, typ string }{
		{"qualified", "import path from std/path", "path.Path"},
		{"selected", "import {Path} from std/path", "Path"},
		{"selected_alias", "import {Path as P} from std/path", "P"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _, errOut := newTestRepl(t)
			for _, src := range []string{
				tc.imp,
				"let p = " + tc.typ + `.fromString("/tmp/example")?`,
			} {
				res, err := r.Eval(src, true)
				if err != nil || res.Status != 0 {
					t.Fatalf("%q: %+v %v\n%s", src, res, err, errOut.String())
				}
			}
			res, err := r.Eval("p", true)
			if err != nil || res.Status != 0 {
				t.Fatalf("read p: %+v %v\n%s", res, err, errOut.String())
			}
		})
	}
}

func TestReplGenericAliasTypeRoundTrip(t *testing.T) {
	r, _, errOut := newTestRepl(t)
	for _, src := range []string{
		"import path from std/path",
		`let paths = [path.Path.fromString("/tmp")?]`,
		"let maybe = Some(paths[0])",
	} {
		res, err := r.Eval(src, true)
		if err != nil || res.Status != 0 {
			t.Fatalf("%q: %+v %v\n%s", src, res, err, errOut.String())
		}
	}
	res, err := r.Eval("paths.len()", true)
	if err != nil || res.Status != 0 || res.Display != "1" {
		t.Fatalf("read paths: %+v %v\n%s", res, err, errOut.String())
	}
}

func TestReplClosureBindingRoundTrip(t *testing.T) {
	for _, tc := range []struct{ name, setup string }{
		{"plain", "let f = (x: Int) => x + 2"},
		{"capture", "let y = 2"},
		{"capture_same_cell", "let y = 2\nlet f = (x: Int) => x + y"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _, errOut := newTestRepl(t)
			res, err := r.Eval(tc.setup, true)
			if err != nil || res.Status != 0 {
				t.Fatalf("setup %q: %+v %v\n%s", tc.setup, res, err, errOut.String())
			}
			if tc.name == "capture" {
				res, err = r.Eval("let f = (x: Int) => x + y", true)
				if err != nil || res.Status != 0 {
					t.Fatalf("setup f: %+v %v\n%s", res, err, errOut.String())
				}
			}
			res, err = r.Eval("f(40)", true)
			if err != nil || res.Status != 0 || res.Display != "42" {
				t.Fatalf("call closure: %+v %v\n%s", res, err, errOut.String())
			}
		})
	}
}

func TestReplFailedDeclarationCellRecovers(t *testing.T) {
	for name, decl := range map[string]string{
		"type":     "type New = { n Int }",
		"function": "fn next() -> Int { 42 }",
	} {
		t.Run(name, func(t *testing.T) {
			r, out, errOut := newTestRepl(t)
			cells := []string{
				"import error from std/error",
				"let x = 41",
				decl + `; fail error.text("expected-stop")`,
				`print "retained=${x}"`,
				`print "alive"`,
			}
			for i, src := range cells {
				res, err := r.Eval(src, true)
				if err != nil {
					t.Fatal(err)
				}
				if i == 2 {
					if res.Status == 0 || !strings.Contains(res.Message, "expected-stop") {
						t.Fatalf("failure cell: %+v\n%s", res, errOut.String())
					}
					continue
				}
				if res.Status != 0 {
					t.Fatalf("cell %d %q: %+v\n%s", i, src, res, errOut.String())
				}
			}
			if got := out.String(); got != "retained=41\nalive\n" {
				t.Fatalf("continued cell output = %q, want retained=41 and alive", got)
			}
		})
	}
}

func TestReplClosureSurvivesLaterDeclarations(t *testing.T) {
	cells := []string{
		"type Kind = | First | Second",
		"let k = Kind.Second",
		"let f = () => k",
		`print "before=${debug(&f())}"`,
		"import text from std/text",
		`print "lines=${text.lines("a\nb").len()}"`,
		`print "after=${debug(&f())}"`,
	}
	r, _, errOut := newTestRepl(t)
	for i, src := range cells {
		res, err := r.Eval(src, true)
		if err != nil || res.Status != 0 {
			t.Fatalf("cell %d %q: %+v %v\n%s", i, src, res, err, errOut.String())
		}
	}
}

func TestReplFunctionValueSurvivesLaterDeclarations(t *testing.T) {
	cells := []string{
		"fn value() -> Int? { Some(42) }",
		"let f = value",
		`print "before=${f() || 0}"`,
		"import text from std/text",
		`print "lines=${text.lines("a\nb").len()}"`,
		`print "after=${f() || 0}"`,
	}
	r, _, errOut := newTestRepl(t)
	for i, src := range cells {
		res, err := r.Eval(src, true)
		if err != nil || res.Status != 0 {
			t.Fatalf("cell %d %q: %+v %v\n%s", i, src, res, err, errOut.String())
		}
	}
}
