package driver_test

import "strings"

// withoutW900 drops the `noalloc` deprecation blocks so a test can assert on the remaining diagnostics.
func withoutW900(rendered string) string {
	var keep []string
	skip := false
	for _, line := range strings.SplitAfter(rendered, "\n") {
		switch {
		case strings.HasPrefix(line, "warning[W900]"):
			skip = true
		case skip && strings.TrimSpace(line) == "":
			skip = false
			continue
		}
		if !skip {
			keep = append(keep, line)
		}
	}
	return strings.TrimLeft(strings.Join(keep, ""), "\n")
}
