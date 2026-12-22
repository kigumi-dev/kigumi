package runtimegen

import (
	_ "embed"
	"strings"
)

//go:embed runtime/freestanding_symbols.txt
var freestandingSymbolsTxt string

// FreestandingSymbols lists the symbols a `--sys none` archive for arch may leave undefined:
// the names above the first `[arch]` section of the file plus that arch's own section.
func FreestandingSymbols(arch string) map[string]bool {
	out := map[string]bool{}
	section := ""
	for line := range strings.Lines(freestandingSymbolsTxt) {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "["):
			section = strings.Trim(line, "[]")
		case section == "" || section == arch:
			out[line] = true
		}
	}
	return out
}
