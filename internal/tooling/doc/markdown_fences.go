package doc

import "strings"

func markdownLines(md string) []string {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	return strings.Split(strings.ReplaceAll(md, "\r", "\n"), "\n")
}

func leadingSpaces(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

func stripFenceIndent(line string, indent int) string {
	return line[min(leadingSpaces(line), indent):]
}

func nestedSnippetFence(line string) bool {
	line = strings.TrimLeft(line, " \t")
	line = strings.TrimLeft(line, ">*-+0123456789.) \t")
	_, width, info := fenceLine(line)
	words := strings.Fields(info)
	return width > 0 && len(words) > 1 && words[0] == "kigumi"
}
