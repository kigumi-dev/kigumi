package doc

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

type snippet struct {
	page, mode, source, output string
	line                       int
	codes                      []string
}

type codeFence struct {
	info, body string
	line       int
	closed     bool
}

var snippetCode = regexp.MustCompile(`^E[0-9]+$`)

func snippets(pages map[string]string) ([]snippet, error) {
	paths := make([]string, 0, len(pages))
	for path := range pages {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var out []snippet
	for _, page := range paths {
		blocks, err := codeFences(pages[page])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", page, err)
		}
		for i := 0; i < len(blocks); i++ {
			b := blocks[i]
			info := strings.Fields(b.info)
			if len(info) < 2 || info[0] != "kigumi" {
				continue
			}
			s := snippet{page: page, line: b.line, mode: info[1], source: b.body}
			switch s.mode {
			case "compile", "run":
				if len(info) != 2 {
					return nil, s.errorf("use `kigumi %s` without additional attributes", s.mode)
				}
			case "compile-fail":
				if len(info) < 3 {
					return nil, s.errorf("compile-fail needs expected error codes, for example `kigumi compile-fail E400`")
				}
				for _, code := range info[2:] {
					if !snippetCode.MatchString(code) {
						return nil, s.errorf("invalid error code %q; use codes such as E400", code)
					}
				}
				s.codes = info[2:]
			default:
				return nil, s.errorf("unknown snippet mode %q; use compile, run, or compile-fail", s.mode)
			}
			if strings.TrimSpace(s.source) == "" {
				return nil, s.errorf("snippet source is empty")
			}
			if s.mode == "run" {
				if i+1 == len(blocks) || blocks[i+1].info != "text stdout" {
					return nil, s.errorf("run needs a following `text stdout` fence containing its exact output")
				}
				i++
				if !blocks[i].closed {
					return nil, s.errorf("text stdout fence is not closed")
				}
				s.output = blocks[i].body
			}
			out = append(out, s)
		}
	}
	return out, nil
}

func (s snippet) errorf(format string, args ...any) error {
	return fmt.Errorf("%s:%d: %s", s.page, s.line, fmt.Sprintf(format, args...))
}

func codeFences(md string) ([]codeFence, error) {
	lines := markdownLines(md)
	var out []codeFence
	for i := 0; i < len(lines); i++ {
		mark, width, info := fenceLine(lines[i])
		if width == 0 && nestedSnippetFence(lines[i]) {
			return nil, fmt.Errorf("line %d: annotated snippets must use top-level fences indented by at most three spaces", i+1)
		}
		if width == 0 || mark == '`' && strings.ContainsRune(info, '`') {
			continue
		}
		b := codeFence{info: info, line: i + 1}
		indent := leadingSpaces(lines[i])
		var body strings.Builder
		closed := false
		for i++; i < len(lines); i++ {
			endMark, endWidth, endInfo := fenceLine(lines[i])
			if endMark == mark && endWidth >= width && endInfo == "" {
				closed = true
				break
			}
			body.WriteString(stripFenceIndent(lines[i], indent))
			body.WriteByte('\n')
		}
		infoWords := strings.Fields(b.info)
		if !closed && len(infoWords) > 1 && infoWords[0] == "kigumi" {
			return nil, fmt.Errorf("line %d: annotated snippet fence is not closed", b.line)
		}
		b.closed = closed
		b.body = body.String()
		out = append(out, b)
	}
	return out, nil
}

func fenceLine(line string) (byte, int, string) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 || trimmed[0] != '`' && trimmed[0] != '~' {
		return 0, 0, ""
	}
	i := 1
	for i < len(trimmed) && trimmed[i] == trimmed[0] {
		i++
	}
	if i < 3 {
		return 0, 0, ""
	}
	return trimmed[0], i, strings.TrimSpace(trimmed[i:])
}
