package vm

import (
	"fmt"
	"io"

	"kigumi/internal/lang/diag"
)

// NoTestsMatch is a --filter that selects no test, which fails the run instead of passing it vacuously.
type NoTestsMatch struct{ Filter string }

func (e *NoTestsMatch) Error() string { return fmt.Sprintf("no test matches --filter %q", e.Filter) }

type testFailure struct {
	id   string
	file string
	line int
}

func writeSummary(out io.Writer, passed, failed, skipped, nativeOnly int, failures []testFailure) error {
	head := "ok"
	if failed > 0 || skipped > 0 {
		head = "FAIL"
	}
	extra := ""
	if nativeOnly > 0 {
		extra = fmt.Sprintf(", %d native-only", nativeOnly)
	}
	line := fmt.Sprintf("%s: %d passed, %d failed, %d skipped%s", head, passed, failed, skipped, extra)
	if diag.PrettyFor(out) {
		icon, color := diag.IconSuccess, diag.Green
		if failed > 0 || skipped > 0 {
			icon, color = diag.IconError, diag.Red
		}
		if _, err := fmt.Fprintf(out, "%s %s %s\n", diag.Cyan("╭─"), icon, color(line)); err != nil {
			return err
		}
		for _, f := range failures {
			if _, err := fmt.Fprintf(out, "%s %s\n", diag.Cyan("│"), diag.Red(fmt.Sprintf("failed %s (%s:%d)", f.id, f.file, f.line))); err != nil {
				return err
			}
		}
		_, err := fmt.Fprintf(out, "%s\n", diag.Cyan("╰─"))
		return err
	}
	if _, err := fmt.Fprintln(out, line); err != nil {
		return err
	}
	for _, f := range failures {
		if _, err := fmt.Fprintf(out, "  failed %s (%s:%d)\n", f.id, f.file, f.line); err != nil {
			return err
		}
	}
	return nil
}
