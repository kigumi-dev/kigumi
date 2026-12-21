package lsp_test

import "testing"

func TestRenameExplicitFieldAndValueKeepEachOther(t *testing.T) {
	source := "type P = { x Int }\nfn f(x: Int) -> P { P { x:x } }\nprint \"${f(1).x}\"\n"
	field, err := renameAt(t, source, 0, 11, "renamed")
	if err != nil {
		t.Fatal(err)
	}
	wantField := "type P = { renamed Int }\nfn f(x: Int) -> P { P { renamed:x } }\nprint \"${f(1).renamed}\"\n"
	if field != wantField {
		t.Fatalf("field rename:\n%s\nwant:\n%s", field, wantField)
	}
	value, err := renameAt(t, source, 1, 5, "renamed")
	if err != nil {
		t.Fatal(err)
	}
	wantValue := "type P = { x Int }\nfn f(renamed: Int) -> P { P { x:renamed } }\nprint \"${f(1).x}\"\n"
	if value != wantValue {
		t.Fatalf("value rename:\n%s\nwant:\n%s", value, wantValue)
	}
}
