package pkgconfig

import (
	"fmt"
	"strings"
)

func words(s string) ([]string, error) {
	var out []string
	var word strings.Builder
	var quote byte
	escaped, started := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case escaped:
			if quote == '"' && c != '"' && c != '\\' && c != '$' && c != '`' && c != '\n' {
				word.WriteByte('\\')
			}
			if c != '\n' {
				word.WriteByte(c)
			}
			escaped = false
		case c == '\\' && quote != '\'':
			escaped, started = true, true
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				word.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote, started = c, true
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if started {
				out = append(out, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteByte(c)
			started = true
		}
	}
	if escaped || quote != 0 {
		return nil, fmt.Errorf("unterminated quote or escape in pkg-config output")
	}
	if started {
		out = append(out, word.String())
	}
	return out, nil
}
