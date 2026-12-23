package diag_test

import (
	"strings"
	"testing"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

func TestRender(t *testing.T) {
	f := token.NewFile("a.kg", []byte("let x = foo bar baz\nlet y = 1\n"))
	d := diag.Errorf(diag.At(f, token.Span{Start: 12, End: 15}), "whitespace call chain is not allowed").
		WithNote(diag.At(f, token.Span{Start: 8, End: 11}), "callee is here").
		WithHelp("wrap the arguments in parentheses")
	d.Code = "E700"
	want := "error[E700]: whitespace call chain is not allowed\n" +
		" --> a.kg:1:13\n" +
		"  |\n" +
		"1 | let x = foo bar baz\n" +
		"  |             ^^^\n" +
		"  = help: wrap the arguments in parentheses\n" +
		"note: callee is here\n" +
		" --> a.kg:1:9\n" +
		"  |\n" +
		"1 | let x = foo bar baz\n" +
		"  |         ^^^\n" +
		"\n"
	if got := diag.Render(f, d); got != want {
		t.Errorf("Render mismatch\n got: %q\nwant: %q", got, want)
	}
}

// Colors wrap the words a reader scans for and leave the text intact.
func TestRenderColor(t *testing.T) {
	diag.UseColor(true)
	defer diag.UseColor(false)
	diag.UsePretty(false)
	f := token.NewFile("a.kg", []byte("let x = 1\n"))
	got := diag.Render(f, diag.Warnf(diag.At(f, token.Span{Start: 4, End: 5}), "unused"))
	if want := "\x1b[1;33mwarning\x1b[0m\x1b[1m: unused\x1b[0m\n"; got[:len(want)] != want {
		t.Errorf("colored header = %q", got[:len(want)])
	}
	if strings.Contains(got, diag.IconWarning) || strings.Contains(got, "┌─▶") {
		t.Errorf("colors alone must not enable pretty decorations:\n%s", got)
	}
}

func TestRenderPretty(t *testing.T) {
	diag.UseColor(false)
	diag.UsePretty(true)
	defer diag.UsePretty(false)
	f := token.NewFile("a.kg", []byte("let x = 1\n"))
	d := diag.Warnf(diag.At(f, token.Span{Start: 4, End: 5}), "unused").WithHelp("remove it")
	got := diag.Render(f, d)
	for _, want := range []string{
		diag.IconWarning + " ",
		"warning: unused",
		"┌─▶",
		"│",
		"╰─",
		diag.IconNote + " help:",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("pretty diagnostic lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\x1b[") {
		t.Errorf("pretty decorations without color must not emit ANSI:\n%q", got)
	}
}

func TestBagSortAndLimit(t *testing.T) {
	f := token.NewFile("a.kg", []byte("abc\n"))
	var b diag.Bag
	b.Add(diag.Errorf(diag.At(f, token.Span{Start: 2, End: 3}), "second"))
	b.Add(diag.Errorf(diag.At(f, token.Span{Start: 0, End: 1}), "first"))
	ds := b.Sorted()
	if len(ds) != 2 || ds[0].Msg != "first" {
		t.Fatalf("sorted = %+v", ds)
	}
}

// A note may point into another file than the diagnostic.
func TestRenderAcrossFiles(t *testing.T) {
	store := &token.SourceStore{}
	a, b := token.NewFile("a.kg", []byte("let x = 1\n")), token.NewFile("b.kg", []byte("let x = 2\n"))
	store.Add(a)
	store.Add(b)
	d := diag.Errorf(diag.At(a, token.Span{Start: 4, End: 5}), "redeclared").WithNote(diag.At(b, token.Span{Start: 4, End: 5}), "first here")
	got := diag.Render(store, d)
	if want := " --> b.kg:1:5\n"; !contains(got, want) {
		t.Errorf("note location missing in %q", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestRenderEscapesControlBytes(t *testing.T) {
	store := &token.SourceStore{}
	f := token.NewFile("ctl.kg", []byte("let x = \x1b[31m\n"))
	store.Add(f)
	d := diag.Errorf(diag.At(f, token.Span{Start: 8, End: 9}), "bad \x1b[31m")
	got := diag.Render(store, d)
	if contains(got, "\x1b") {
		t.Fatalf("diagnostic leaked a raw ESC: %q", got)
	}
}

func TestRenderTabSourceExpandsToCaretColumn(t *testing.T) {
	src := strings.Repeat("\n", 9) + "\tfoo\n"
	f := token.NewFile("a.kg", []byte(src))
	start := strings.Index(src, "foo")
	d := diag.Errorf(diag.At(f, token.Span{Start: token.Pos(start), End: token.Pos(start + 3)}), "undefined")
	got := diag.Render(f, d)
	if strings.Contains(got, "\t") {
		t.Fatalf("rendered snippet still contains a raw tab: %q", got)
	}
	var sourceLine, caretLine string
	for _, line := range strings.Split(got, "\n") {
		switch {
		case strings.Contains(line, "foo") && strings.HasPrefix(line, "10 | "):
			sourceLine = line
		case strings.Contains(line, "^"):
			caretLine = line
		}
	}
	if sourceLine == "" || caretLine == "" {
		t.Fatalf("missing source or caret line in %q", got)
	}
	if got, want := strings.Index(sourceLine, "foo"), strings.Index(caretLine, "^"); got != want {
		t.Fatalf("source column %d != caret column %d\nsource %q\ncaret  %q", got, want, sourceLine, caretLine)
	}
	if want := "10 |     foo"; sourceLine != want {
		t.Fatalf("source line = %q, want %q", sourceLine, want)
	}
}
