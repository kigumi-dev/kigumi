package syntax_test

import (
	"slices"
	"strings"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

func TestASCIIHexStringEscapes(t *testing.T) {
	for _, tc := range []struct{ literal, want string }{
		{`"\x00\x1b\x7F"`, "\x00\x1b\x7f"},
		{`"\x41\x5a\x61\x7a"`, "AZaz"},
		{`"\x414"`, "A4"},
		{`"\x22\x5c\x24{value}"`, "\"\\${value}"},
		{`"é\u{ff}\x21"`, "éÿ!"},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			tree := parseOK(t, "let s = "+tc.literal+"\n")
			lit := tree.List(tree.Root).At(0).AsLet().Init().AsStringLit()
			if lit.Interps().Len() != 0 {
				t.Fatal("a hex escape introduced interpolation")
			}
			if got := syntax.DecodeString(tc.literal[1 : len(tc.literal)-1]); got != tc.want {
				t.Fatalf("decoded %q, want %q", got, tc.want)
			}
		})
	}
}

func TestASCIIHexCharEscapes(t *testing.T) {
	for _, tc := range []struct {
		literal string
		want    rune
	}{
		{`'\x00'`, 0}, {`'\x1B'`, 0x1b}, {`'\x7f'`, 0x7f},
		{`'\x27'`, '\''}, {`'\x7d'`, '}'},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			parseOK(t, "let c = "+tc.literal+"\nlet s = \"${"+tc.literal+"}\"\n")
			if got, ok := syntax.DecodeChar(tc.literal); !ok || got != tc.want {
				t.Fatalf("decoded %q (%v), want %q", got, ok, tc.want)
			}
		})
	}
}

func TestASCIIHexEscapeDiagnostics(t *testing.T) {
	for _, tc := range []struct{ literal, message, help string }{
		{`"\x"`, "need two hex digits", `\x1b`},
		{`"\x0"`, "need two hex digits", `\x1b`},
		{`"\xG0"`, "need two hex digits", `\x1b`},
		{`'\x'`, "need two hex digits", `\x1b`},
		{`'\xG0'`, "need two hex digits", `\x1b`},
		{`'\x0G'`, "need two hex digits", `\x1b`},
		{`'\x0'`, "need two hex digits", `\x1b`},
		{`"\x80"`, "must be ASCII", `\u{80}`},
		{`"\xFF"`, "must be ASCII", `\u{ff}`},
		{`'\xff'`, "must be ASCII", `\u{ff}`},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			tree := syntax.Parse(token.NewFile("hex.kg", []byte("let s = "+tc.literal+"\nfn after() {}\n")))
			if len(tree.Diags) != 1 {
				t.Fatalf("diagnostics = %v, want 1", diagMessages(tree))
			}
			d := tree.Diags[0]
			if d.Code != syntax.ErrorCode || !strings.Contains(d.Msg, tc.message) || len(d.Help) != 1 || !strings.Contains(d.Help[0], tc.help) {
				t.Fatalf("unexpected diagnostic: %+v", d)
			}
			decls := tree.List(tree.Root)
			if decls.Len() != 2 || decls.At(1).AsFnDecl().Name().Text() != "after" {
				t.Fatalf("lost the following declaration:\n%s", tree.Dump())
			}
		})
	}
}

func TestByteHexEscapesKeepFullRange(t *testing.T) {
	const literal = `b"\x00\x7f\x80\xFF"`
	parseOK(t, "let b = "+literal+"\n")
	if got := syntax.DecodeByteString(literal); !slices.Equal(got, []byte{0, 0x7f, 0x80, 0xff}) {
		t.Fatalf("decoded bytes = %x", got)
	}
}

func TestHexEscapesInShellLiterals(t *testing.T) {
	for _, tc := range []struct {
		literal string
		words   []string
	}{
		{`$"echo \x41\x42"`, []string{"echo", "AB"}},
		{`$"echo \x22a\x20b\x22"`, []string{"echo", "a b"}},
		{`$"echo '\x41 \x42'"`, []string{"echo", "A B"}},
		{`$"echo \x24{value}"`, []string{"echo", "${value}"}},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			tree := parseOK(t, "let p = "+tc.literal+"\n")
			plan := tree.List(tree.Root).At(0).AsLet().Init().AsShellLit().Plan()
			if plan.Len() != 1 {
				t.Fatalf("commands = %d, want 1", plan.Len())
			}
			var words []string
			for word := range plan.At(0).AsShellCmd().Views() {
				var text strings.Builder
				for part := range word.AsShellWord().Views() {
					if part.Kind() != syntax.ShellText {
						t.Fatalf("unexpected shell part: %v", part.Kind())
					}
					v := part.AsShellText()
					text.WriteString(syntax.DecodeShellText(tree.File.Src[v.Start():v.End()], v.Quote()))
				}
				words = append(words, text.String())
			}
			if !slices.Equal(words, tc.words) {
				t.Fatalf("words = %q, want %q", words, tc.words)
			}
			parseOK(t, "let s = \"${"+tc.literal+"}\"\n")
		})
	}
}
