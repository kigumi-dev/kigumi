package diag

import (
	"path/filepath"
	"strings"
)

var displayCwd, displayHome string

// UsePathRoots supplies the process roots used to shorten absolute display paths.
func UsePathRoots(cwd, home string) {
	displayCwd, displayHome = cwd, home
}

// PathRootsKey identifies the process roots used by ShortPath.
func PathRootsKey() string { return displayCwd + "\x00" + displayHome }

// ShortPath formats a filesystem path for pretty output without its full
// absolute form: paths under the working directory stay relative, paths under
// home use ~, and other absolute paths keep only their tail. A trailing
// ":<line>" suffix is preserved.
func ShortPath(p string) string {
	path, suffix := splitLineSuffix(p)
	if path == "" {
		return suffix
	}
	if !filepath.IsAbs(path) {
		clean := filepath.ToSlash(filepath.Clean(path))
		return clean + suffix
	}
	clean := filepath.Clean(path)
	if displayCwd != "" {
		if rel, err := filepath.Rel(displayCwd, clean); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel) + suffix
		}
	}
	if displayHome != "" {
		if rel, err := filepath.Rel(displayHome, clean); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "~/" + filepath.ToSlash(rel) + suffix
		}
	}
	parts := strings.FieldsFunc(filepath.ToSlash(clean), func(r rune) bool { return r == '/' })
	if len(parts) == 0 {
		return clean + suffix
	}
	if len(parts) > 2 {
		parts = parts[len(parts)-2:]
	}
	return "…/" + strings.Join(parts, "/") + suffix
}

func splitLineSuffix(p string) (string, string) {
	i := strings.LastIndexByte(p, ':')
	if i <= 0 || i == len(p)-1 {
		return p, ""
	}
	for _, c := range p[i+1:] {
		if c < '0' || c > '9' {
			return p, ""
		}
	}
	return p[:i], p[i:]
}
