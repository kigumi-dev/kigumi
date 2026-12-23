// Package color resolves CLI color output from flags, the environment, and the stream.
package color

import (
	"fmt"
	"os"
	"strings"
)

// Enabled decides ANSI colors for f: --color always/never settle it, else NO_COLOR turns it off, CLICOLOR_FORCE on,
// and a dumb terminal or a non-terminal stays plain.
func Enabled(mode string, f *os.File) (bool, error) {
	switch mode {
	case "", "auto":
	case "always":
		return true, nil
	case "never":
		return false, nil
	default:
		return false, fmt.Errorf("--color %q: want auto, always, or never", mode)
	}
	if _, off := os.LookupEnv("NO_COLOR"); off {
		return false, nil
	}
	if os.Getenv("CLICOLOR_FORCE") != "" && os.Getenv("CLICOLOR_FORCE") != "0" {
		return true, nil
	}
	if os.Getenv("TERM") == "dumb" || f == nil {
		return false, nil
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0, nil
}

// Flags extracts the root --color, --pretty and --debug values before Cobra parses them, so early errors can still be styled.
func Flags(args []string) (mode, pretty string, debug bool) {
	mode, pretty = "auto", "auto"
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		switch {
		case a == "--color":
			if i+1 < len(args) {
				i++
				mode = args[i]
			}
		case strings.HasPrefix(a, "--color="):
			mode = strings.TrimPrefix(a, "--color=")
		case a == "--pretty":
			if i+1 < len(args) {
				i++
				pretty = args[i]
			}
		case strings.HasPrefix(a, "--pretty="):
			pretty = strings.TrimPrefix(a, "--pretty=")
		case a == "--debug" || a == "-d":
			debug = true
		case strings.HasPrefix(a, "--debug="):
			v := strings.TrimPrefix(a, "--debug=")
			debug = v != "false" && v != "0"
		}
	}
	return mode, pretty, debug
}
