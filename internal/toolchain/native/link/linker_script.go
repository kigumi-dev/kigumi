package link

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type libraryScript struct{ inputs []string }

func parseLibraryScript(data []byte) (libraryScript, bool, error) {
	var script libraryScript
	if !utf8.Valid(data) || strings.IndexByte(string(data), 0) >= 0 {
		return script, false, nil
	}
	tokens, err := libraryScriptWords(string(data))
	if err != nil {
		return script, true, err
	}
	if len(tokens) == 0 {
		return script, false, nil
	}
	switch tokens[0] {
	case "GROUP", "INPUT", "AS_NEEDED", "OUTPUT_FORMAT", "OUTPUT_ARCH":
	case "SEARCH_DIR", "SECTIONS", "INCLUDE", "VERSION", "MEMORY", "ENTRY", "OUTPUT", "TARGET", "EXTERN", "PROVIDE", "ASSERT", "STARTUP", "PHDRS":
		return script, true, fmt.Errorf("unsupported library script directive %s", tokens[0])
	default:
		return script, false, nil
	}
	depth, mode := 0, ""
	for i := 0; i < len(tokens); i++ {
		word := tokens[i]
		switch word {
		case "GROUP", "INPUT", "AS_NEEDED", "OUTPUT_FORMAT", "OUTPUT_ARCH":
			if i+1 == len(tokens) || tokens[i+1] != "(" {
				return script, true, fmt.Errorf("unsupported library script directive %s", word)
			}
			if depth == 0 {
				mode = word
			} else if word != "AS_NEEDED" {
				return script, true, fmt.Errorf("unsupported nested library script directive %s", word)
			}
			i++
			depth++
		case ")":
			depth--
			if depth < 0 {
				return script, true, fmt.Errorf("unmatched library script parenthesis")
			}
		case ";", ",":
		case "(":
			return script, true, fmt.Errorf("unsupported library script expression")
		default:
			if depth == 0 {
				return script, true, fmt.Errorf("unsupported library script directive %s", word)
			}
			switch mode {
			case "GROUP", "INPUT", "AS_NEEDED":
				script.inputs = append(script.inputs, word)
			}
		}
	}
	if depth != 0 {
		return script, true, fmt.Errorf("unclosed library script group")
	}
	return script, true, nil
}

func libraryScriptWords(text string) ([]string, error) {
	var words []string
	for len(text) > 0 {
		text = strings.TrimLeftFunc(text, unicode.IsSpace)
		if text == "" {
			break
		}
		if strings.HasPrefix(text, "/*") {
			end := strings.Index(text[2:], "*/")
			if end < 0 {
				return nil, fmt.Errorf("unclosed library script comment")
			}
			text = text[end+4:]
			continue
		}
		if text[0] == '#' {
			_, text, _ = strings.Cut(text, "\n")
			continue
		}
		if strings.ContainsRune("();,", rune(text[0])) {
			words = append(words, text[:1])
			text = text[1:]
			continue
		}
		if text[0] == '"' || text[0] == '\'' {
			quote := text[0]
			end := strings.IndexByte(text[1:], quote)
			if end < 0 {
				return nil, fmt.Errorf("unclosed library script path")
			}
			words = append(words, text[1:end+1])
			text = text[end+2:]
			continue
		}
		end := strings.IndexFunc(text, func(c rune) bool { return unicode.IsSpace(c) || strings.ContainsRune("();,", c) })
		if end < 0 {
			end = len(text)
		}
		words = append(words, text[:end])
		text = text[end:]
	}
	return words, nil
}
