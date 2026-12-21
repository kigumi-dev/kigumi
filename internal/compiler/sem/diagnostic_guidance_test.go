package sem_test

import (
	"strings"
	"testing"
)

func TestAssignmentPoisonDiagnostics(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src string
		want      []string
		reject    []string
	}{
		{"unknown", `fn f() { missing = other }`, []string{"undefined name `missing`", "undefined name `other`"}, []string{"E703"}},
		{"compound", `fn f() { missing += other }`, []string{"undefined name `missing`", "undefined name `other`"}, []string{"E703"}},
		{"member", `fn f() { missing.field = other }`, []string{"undefined name `missing`", "undefined name `other`"}, []string{"E703"}},
		{"missing_field", "type R = { pub mut value Int }\nfn f(mut r: R) { r.missing = other }", []string{"E510", "undefined name `other`"}, []string{"E703"}},
		{"index", `fn f() { missing[0] = other }`, []string{"undefined name `missing`", "undefined name `other`"}, []string{"E703"}},
		{"immutable", `fn f() { let x = 1; x = other }`, []string{"E701", "undefined name `other`"}, nil},
		{"non_place", `fn f() { 1 = other }`, []string{"E703", "undefined name `other`"}, nil},
		{"script", "let mut global = 0\nfn bump() { global = global + 1 }", []string{"undefined name `global`", "script-local `let`", "pass `global` as a parameter"}, []string{"E703", "W101"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := checkArgon(t, tc.src).Render()
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q:\n%s", want, out)
				}
			}
			for _, reject := range tc.reject {
				if strings.Contains(out, reject) {
					t.Errorf("unexpected %q:\n%s", reject, out)
				}
			}
		})
	}
}

func TestUnresolvedStandardNameHelp(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, help string }{
		{"map_type", `fn f(m: Map[String, Int]) {}`, "import {Map} from std/map"},
		{"map_value", `fn f() { Map.empty[String, Int]() }`, "import {Map} from std/map"},
		{"box", `fn f(x: Box[Int]) {}`, "import {Box} from std/alloc"},
		{"shared", `fn f(x: Shared[Int]) {}`, "import {Shared} from std/alloc"},
		{"task", `fn f(x: Task[Int]) {}`, "import {Task} from std/task"},
		{"host", `fn main(host: Host) {}`, "import {Host} from std/os"},
		{"unit_type", `fn main() -> Unit { () }`, "`Unit` was renamed to `Void`; write `()` for its value"},
		{"unit_result", `fn main() -> Unit! { Ok(()) }`, "`Unit` was renamed to `Void`; write `()` for its value"},
		{"unit_value", `fn f() -> Void! { Ok(Unit) }`, "`Unit` was renamed to `Void`; write `()` for its value"},
		{"similar_name", `fn f(Mop: Int) { let x = Map }`, "import {Map} from std/map"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := checkArgon(t, tc.src).Render()
			if !strings.Contains(out, "error[E100]") || !strings.Contains(out, tc.help) {
				t.Fatalf("missing unresolved-name help %q:\n%s", tc.help, out)
			}
			if strings.Contains(out, "did you mean") || strings.Contains(out, "error[E244]") {
				t.Fatalf("secondary guidance:\n%s", out)
			}
		})
	}
}

func TestDiagnosticHelpRespectsDeclaredNames(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"type Map = { pub value Int }\nfn f(m: Map) -> Int { m.value }",
		"fn f(Map: Int) -> Int { Map }",
		"type Unit = { pub value Int }\nfn f(x: Unit) -> Int { x.value }",
		"let mut total = 0\ntotal += 1\nprint \"${total}\"",
		"let mut total = 0\nlet bump = () => { total += 1 }\nbump()",
	} {
		out := checkArgon(t, src).Render()
		if strings.Contains(out, "import {Map}") || strings.Contains(out, "was renamed") || strings.Contains(out, "W101") {
			t.Errorf("misleading guidance for %q:\n%s", src, out)
		}
		if strings.Contains(out, "error[") {
			t.Errorf("valid source rejected:\n%s", out)
		}
	}
}

func TestMainSignatureKeepsIndependentErrors(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"import {Host} from std/os\nfn main(host: Host) -> Int { 1 }",
		"fn main(host: Int) {}",
		"fn main() -> Result[Void, String] { Ok(()) }",
		"type Host = { pub value Int }\nfn main(host: Host) {}",
		"fn main(host: Host) -> Int { 1 }",
	} {
		if out := checkArgon(t, src).Render(); !strings.Contains(out, "error[E244]") {
			t.Errorf("missing invalid-main error:\n%s", out)
		}
	}
}

func TestDisplayDiagnosticHelp(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, code, help string }{
		{"display", `fn f(n: Int) -> String { n.display() }`, "E510", `"${value}"`},
		{"to_string", `fn f(n: Int) -> String { n.toString() }`, "E510", `"${value}"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := checkArgon(t, tc.src).Render()
			if !strings.Contains(out, "error["+tc.code+"]") || !strings.Contains(out, tc.help) {
				t.Fatalf("missing %s help %q:\n%s", tc.code, tc.help, out)
			}
			if strings.Contains(out, "did you mean") {
				t.Fatalf("misleading alternative:\n%s", out)
			}
		})
	}
}

func TestUnresolvedHelpDoesNotReplaceKnownFunction(t *testing.T) {
	t.Parallel()
	out := checkArgon(t, "fn Map() -> Int { 1 }\nfn f() { let xs = Array.empty[Map]() }").Render()
	if !strings.Contains(out, "error[") || strings.Contains(out, "import {Map}") {
		t.Fatalf("known function must not be treated as an unimported type:\n%s", out)
	}
}

func TestSuggestedDiagnosticCodeChecks(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"import {Map} from std/map\nfn f(m: Map[String, Int]) {}",
		"import {Box, Shared} from std/alloc\nfn f(b: Box[Int], s: Shared[Int]) {}",
		"import {Task} from std/task\nfn f(t: Task[Int]) {}",
		"import {Host} from std/os\nfn main(host: Host) {}",
		"fn main() -> Void! { Ok(()) }",
		`fn f(a: String, b: String) -> String { "${a}${b}" }`,
		`fn f(a: String, b: String) -> String { a.concat(b) }`,
		`fn f(n: Int) -> String { "${n}" }`,
		"fn bump(global: &mut Int) { *global += 1 }\nlet mut global = 0\nbump(&mut global)",
	} {
		if res := checkArgon(t, src); res.HasErrors() {
			t.Errorf("suggested code fails:\n%s", res.Render())
		}
	}
}

func TestPrintArgHelpShowsParenthesizedCall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, want string }{
		{"print_extra", `print("a", "b")`, "print(\"text\")"},
		{"print_whitespace_extra", `print "a" "b"`, "print(\"text\")"},
		{"print_zero", `print()`, "print(\"text\")"},
		{"eprint_extra", `eprint("a", "b")`, "eprint(\"text\")"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := checkArgon(t, tc.src).Render()
			if !strings.Contains(out, "`"+tc.want+"`") {
				t.Fatalf("missing E519 parenthesized help `%s`:\n%s", tc.want, out)
			}
			callee := strings.TrimSuffix(tc.want, `("text")`)
			if !strings.Contains(out, "`"+callee+"(f(x))`") {
				t.Fatalf("missing nested-call example:\n%s", out)
			}
		})
	}
}
