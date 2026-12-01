package printer_test

import (
	"strings"
	"testing"
	"time"

	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
)

// printChainTiming parses an n-term `1 + 1 + ...` expression and times
// printer.Print alone.
func printChainTiming(t *testing.T, n int) (out string, elapsed time.Duration) {
	t.Helper()
	src := "fn f() {\n    1" + strings.Repeat(" + 1", n-1) + "\n}\n"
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

// A left-nested binary chain once made the printer's lastTok walk each node's
// whole span and its comment probes rescan from token zero, so a 300k-term
// expression did not finish in minutes. Printing must stay roughly linear in
// the source size.
func TestPrintLongBinaryChainStaysFast(t *testing.T) {
	const baseline = 500
	const n = 20000
	baseOut, baseElapsed := printChainTiming(t, baseline)
	out, elapsed := printChainTiming(t, n)
	for range 2 {
		_, sample := printChainTiming(t, baseline)
		baseElapsed = min(baseElapsed, sample)
		_, sample = printChainTiming(t, n)
		elapsed = min(elapsed, sample)
	}
	if out == "" || len(out) > 6*n {
		t.Fatalf("output length = %d, want bounded nonempty output", len(out))
	}
	if twice := printer.Print(syntax.Parse(token.NewFile("again", []byte(out)))); twice != out {
		t.Fatal("long chain formatting is not idempotent")
	}
	if baseElapsed < 100*time.Microsecond {
		baseElapsed = 100 * time.Microsecond // floor: avoid timer-noise ratios
	}
	baseThroughput := float64(baseElapsed) / float64(len(baseOut))
	throughput := float64(elapsed) / float64(len(out))
	const slack = 10
	if throughput > baseThroughput*slack {
		t.Fatalf("printing %d chained terms cost %.2f ns/byte vs %.2f ns/byte at n=%d; want roughly flat per-byte cost", n, throughput, baseThroughput, baseline)
	}
}
