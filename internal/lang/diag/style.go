package diag

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// colors is process-wide: the CLI sets it once from --color, NO_COLOR and whether stderr is a terminal.
var colors bool

// prettyMode is process-wide and defaults to plain output for library callers;
// the CLI resolves --pretty before using decorated formatting.
var prettyMode = "never"

// UseColor switches colored rendering on or off.
func UseColor(on bool) { colors = on }

// Colored reports whether rendering currently carries colors.
func Colored() bool { return colors }

// UsePrettyMode selects decorated formatting: auto follows the output stream,
// while always and never force it on or off.
func UsePrettyMode(mode string) error {
	switch mode {
	case "", "auto":
		prettyMode = "auto"
	case "always":
		prettyMode = "always"
	case "never":
		prettyMode = "never"
	default:
		return fmt.Errorf("--pretty %q: want auto, always, or never", mode)
	}
	return nil
}

// UsePretty switches decorated formatting on or off for library callers and tests.
func UsePretty(on bool) {
	if on {
		prettyMode = "always"
	} else {
		prettyMode = "never"
	}
}

// PrettyFor reports whether w should receive decorated formatting.
func PrettyFor(w io.Writer) bool {
	switch prettyMode {
	case "always":
		return true
	case "never":
		return false
	}
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// Pretty reports whether stderr should receive decorated formatting.
func Pretty() bool { return PrettyFor(os.Stderr) }

// The palette follows rustc: the severity word in its own color, the
// location arrow and gutter in blue, help in cyan, everything bold that a
// reader scans for.
const (
	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiDim    = "\x1b[2m"
	ansiRed    = "\x1b[1;31m"
	ansiYellow = "\x1b[1;33m"
	ansiGreen  = "\x1b[1;32m"
	ansiCyan   = "\x1b[1;36m"
	ansiBlue   = "\x1b[1;34m"
)

const (
	IconError      = "❌"
	IconWarning    = "⚠️"
	IconNote       = "💡"
	IconSuccess    = "✅"
	IconBuild      = "🔨"
	IconReuse      = "♻️"
	IconPackage    = "📦"
	IconLink       = "🔗"
	IconSize       = "📏"
	IconShield     = "🛡️"
	IconCycle      = "🔁"
	IconCapability = "✨"
	IconResource   = "🌿"
	IconOverrides  = "🧩"
	IconHost       = "🖥️"
	IconNative     = "🧱"
	IconGear       = "⚙️"
	IconTime       = "⏱️"
	IconSkip       = "⏭️"
	IconPanic      = "💥"
	IconInfo       = "ℹ️"
	IconFetch      = "📥"
	IconMove       = "🔄"
	IconResolve    = "🔎"
)

func Bold(text string) string   { return paint(ansiBold, text) }
func Dim(text string) string    { return paint(ansiDim, text) }
func Red(text string) string    { return paint(ansiRed, text) }
func Yellow(text string) string { return paint(ansiYellow, text) }
func Green(text string) string  { return paint(ansiGreen, text) }
func Cyan(text string) string   { return paint(ansiCyan, text) }
func Blue(text string) string   { return paint(ansiBlue, text) }

func severityIcon(s Severity) string {
	switch s {
	case Error:
		return IconError
	case Warning:
		return IconWarning
	}
	return IconNote
}

func paint(code, text string) string {
	if !colors {
		return text
	}
	return code + text + ansiReset
}

func severityColor(s Severity) string {
	switch s {
	case Error:
		return ansiRed
	case Warning:
		return ansiYellow
	}
	return ansiGreen
}

// underlineColor marks a primary span in the severity's color and a
// note's secondary span in blue, so the eye finds the cause first.
func underlineColor(s Severity) string {
	if s == Note {
		return ansiBlue
	}
	return severityColor(s)
}

// Prefix colors a runtime prefix such as `panic` or `error` the way the
// same severity is colored in a diagnostic.
func Prefix(word string) string {
	pretty := Pretty()
	switch word {
	case "error":
		out := paint(ansiRed, word)
		if pretty {
			return IconError + " " + out
		}
		return out
	case "panic":
		out := paint(ansiRed, word)
		if pretty {
			return IconPanic + " " + out
		}
		return out
	case "warning":
		out := paint(ansiYellow, word)
		if pretty {
			return IconWarning + " " + out
		}
		return out
	case "note":
		out := paint(ansiBold, word)
		if pretty {
			return IconNote + " " + out
		}
		return out
	}
	return paint(ansiBold, word)
}

// ErrorLine renders one CLI error headline; continuation lines keep their own formatting.
func ErrorLine(msg string) string {
	head, rest, more := strings.Cut(msg, "\n")
	if Pretty() {
		out := paint(ansiRed, IconError+" error:") + paint(ansiBold, " "+head)
		if more {
			for _, line := range strings.Split(rest, "\n") {
				out += "\n" + paint(ansiRed, "│") + " " + line
			}
		}
		return out + "\n"
	}
	out := paint(ansiRed, "error:") + paint(ansiBold, " "+head)
	if more {
		out += "\n" + rest
	}
	return out + "\n"
}

// WarningLine renders one CLI warning headline; continuation lines keep their own formatting.
func WarningLine(msg string) string {
	head, rest, more := strings.Cut(msg, "\n")
	if Pretty() {
		out := paint(ansiYellow, IconWarning+" warning:") + paint(ansiBold, " "+head)
		if more {
			for _, line := range strings.Split(rest, "\n") {
				out += "\n" + paint(ansiYellow, "│") + " " + line
			}
		}
		return out + "\n"
	}
	out := paint(ansiYellow, "warning:") + paint(ansiBold, " "+head)
	if more {
		out += "\n" + rest
	}
	return out + "\n"
}
