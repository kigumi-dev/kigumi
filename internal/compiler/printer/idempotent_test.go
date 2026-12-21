package printer_test

import (
	devfixture "kigumi/internal/devkit/fixture"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

// printTiming parses n nested blocks and times printer.Print alone.
func printTiming(t *testing.T, n int) (out string, elapsed time.Duration) {
	t.Helper()
	src := "fn f() {\n" + strings.Repeat("{\n", n) + "1\n" + strings.Repeat("}\n", n) + "}\n"
	tree := syntax.Parse(token.NewFile("x", []byte(src)))
	for _, d := range tree.Diags {
		if d.Severity == diag.Error {
			t.Fatalf("fixture must parse without errors: %v", d)
		}
	}
	start := time.Now()
	out = printer.Print(tree)
	return out, time.Since(start)
}

func TestPrintDeepNestingStaysFast(t *testing.T) {
	const n = 3000 // block nesting; under the parser's depth limit
	const baseline = 300
	baseOut, baseElapsed := printTiming(t, baseline)
	out, elapsed := printTiming(t, n)
	for range 2 {
		_, sample := printTiming(t, baseline)
		baseElapsed = min(baseElapsed, sample)
		_, sample = printTiming(t, n)
		elapsed = min(elapsed, sample)
	}
	if out == "" || len(out) > 400*n {
		t.Fatalf("output length = %d, want bounded nonempty output", len(out))
	}
	if twice := printer.Print(syntax.Parse(token.NewFile("again", []byte(out)))); twice != out {
		t.Fatal("deep formatting is not idempotent")
	}
	if baseElapsed < 100*time.Microsecond {
		baseElapsed = 100 * time.Microsecond // floor: avoid timer-noise ratios
	}
	baseThroughput := float64(baseElapsed) / float64(len(baseOut))
	throughput := float64(elapsed) / float64(len(out))
	const slack = 10
	if throughput > baseThroughput*slack {
		t.Fatalf("printing %d nested blocks cost %.2f ns/byte vs %.2f ns/byte at n=%d; want roughly flat per-byte cost", n, throughput, baseThroughput, baseline)
	}
}

// TestIdempotent checks fmt(fmt(s)) == fmt(s) and parse(fmt(s)) == parse(s)
// via tree dumps; fixtures under testdata/fmt also pin canonical output.
func TestIdempotent(t *testing.T) {
	files, err := devfixture.Corpus("../../..", "parser")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no parser fixtures")
	}
	for _, path := range devfixture.ShardPaths(files) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			src := readSrc(t, path)
			tree := syntax.Parse(token.NewFile("a", []byte(src)))
			for _, d := range tree.Diags {
				if d.Severity == diag.Error {
					t.Skip("fixture has errors")
				}
			}
			once := printer.Print(tree)
			again := syntax.Parse(token.NewFile("b", []byte(once)))
			if len(again.Diags) > 0 {
				t.Fatalf("formatted output does not parse:\n%s\n%v", once, again.Diags[0])
			}
			if got, want := dropVoidReturns(normalizeImports(stripNoise(again.Dump()))), dropVoidReturns(normalizeImports(stripNoise(tree.Dump()))); got != want {
				t.Errorf("parse(fmt(s)) != parse(s)\n--- fmt ---\n%s\n--- got ---\n%s--- want ---\n%s", once, got, want)
			}
			if twice := printer.Print(again); twice != once {
				t.Errorf("fmt is not idempotent\n--- once ---\n%s--- twice ---\n%s", once, twice)
			}
		})
	}
}

var voidReturn = regexp.MustCompile(`ret: TypePath\n\s+Path Void\n`)

// dropVoidReturns makes a tree dump insensitive to an explicit `-> Void`, which the formatter omits.
func dropVoidReturns(dump string) string { return voidReturn.ReplaceAllString(dump, "ret: -\n") }

// normalizeImports makes a tree dump insensitive to the order of a run of
// top-level imports and of the names inside one, which the formatter sorts
// without changing any binding.
func normalizeImports(dump string) string {
	lines := strings.Split(dump, "\n")
	var out, blocks []string
	flush := func() {
		sort.Strings(blocks)
		out = append(out, blocks...)
		blocks = nil
	}
	for i := 0; i < len(lines); {
		if strings.HasPrefix(lines[i], "  ImportDecl") {
			j := i + 1
			for j < len(lines) && strings.HasPrefix(lines[j], "    ") {
				j++
			}
			blk := append([]string{}, lines[i:j]...)
			sort.Strings(blk[1:])
			blocks = append(blocks, strings.Join(blk, "\n"))
			i = j
			continue
		}
		if blocks != nil {
			flush()
		}
		out = append(out, lines[i])
		i++
	}
	if blocks != nil {
		flush()
	}
	return strings.Join(out, "\n")
}

func TestFmtCorpus(t *testing.T) {
	files, err := devfixture.Corpus("../../..", "fmt")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fmt fixtures")
	}
	for _, path := range devfixture.ShardPaths(files) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			i := strings.Index(string(raw), "-- expect --\n")
			src := strings.TrimPrefix(string(raw[:i]), "-- src --\n")
			tree := syntax.Parse(token.NewFile("a", []byte(src)))
			for _, d := range tree.Diags {
				if d.Severity == diag.Error {
					t.Fatalf("fixture must parse without errors: %v", d)
				}
			}
			got := printer.Print(tree)
			if reparsed := syntax.Parse(token.NewFile("b", []byte(got))); hasSyntaxError(reparsed) {
				t.Fatalf("formatted output does not parse:\n%s\n%v", got, reparsed.Diags[0])
			}
			if again := printer.Print(syntax.Parse(token.NewFile("b", []byte(got)))); again != got {
				t.Errorf("second run differs\n--- first ---\n%s--- second ---\n%s", got, again)
			}
			if os.Getenv("UPDATE") == "1" {
				if err := os.WriteFile(path, []byte("-- src --\n"+src+"-- expect --\n"+got), 0o644); err != nil {
					t.Fatalf("update %s: %v", path, err)
				}
				return
			}
			if want := string(raw[i+len("-- expect --\n"):]); got != want {
				t.Errorf("mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
			}
		})
	}
}

func hasSyntaxError(tree *syntax.Tree) bool {
	for _, d := range tree.Diags {
		if d.Severity == diag.Error {
			return true
		}
	}
	return false
}

// TestFormattingKeepsEveryComment fails when formatting loses or duplicates a
// comment in a fixture corpus. Comments may move (an attribute reordered or a
// list put one element per line) but each must survive exactly once.
func TestFormattingKeepsEveryComment(t *testing.T) {
	for _, kind := range []string{"fmt", "parser"} {
		files, err := devfixture.Corpus("../../..", kind)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Fatalf("no %s fixtures", kind)
		}
		for _, path := range devfixture.ShardPaths(files) {
			t.Run(kind+"/"+filepath.Base(path), func(t *testing.T) {
				src := readSrc(t, path)
				tree := syntax.Parse(token.NewFile("a", []byte(src)))
				if hasSyntaxError(tree) {
					t.Skip("fixture has errors")
				}
				got := printer.Print(tree)
				if want, have := commentTexts(src), commentTexts(got); !reflect.DeepEqual(want, have) {
					t.Errorf("comments changed\n--- want ---\n%q\n--- got ---\n%q\n--- output ---\n%s", want, have, got)
				}
			})
		}
	}
}

// commentTexts is every comment token's text, sorted so a comment may move
// between lines but a lost or duplicated one still shows up as a difference.
func commentTexts(src string) []string {
	var out []string
	for _, tk := range syntax.Parse(token.NewFile("x", []byte(src))).Toks {
		if tk.Kind.IsTrivia() && tk.Kind != token.Newline {
			out = append(out, tk.Text([]byte(src)))
		}
	}
	sort.Strings(out)
	return out
}

func readSrc(t *testing.T, path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	i := strings.Index(s, "-- expect --\n")
	return strings.TrimPrefix(s[:i], "-- src --\n")
}

// stripNoise maps a dump to the normalized AST: whitespace calls and
// ordinary calls are the same call, and `pub(self)` is the same as no
// visibility.
func stripNoise(dump string) string {
	r := strings.NewReplacer("WsCall\n", "Call\n", "vis: Visibility self\n", "vis: -\n")
	return r.Replace(dump)
}
