package link

import (
	"path/filepath"
	"strings"

	buildconfig "kigumi/internal/toolchain/config"
)

var pathValueFlags = map[string]bool{
	"-I": true, "-L": true, "-T": true,
	"-isystem": true, "-iquote": true, "-idirafter": true, "-isysroot": true,
	"-include": true, "-imacros": true,
	"--sysroot": true, "--script": true, "--version-script": true, "-version-script": true,
}

var joinedPathFlags = []string{
	"-isystem", "-iquote", "-idirafter", "-isysroot",
	"--sysroot=", "--script=", "--version-script=", "-version-script=",
	"-I", "-L", "-T", "-imacros", "-include",
}

var linkerPathOptions = map[string]bool{
	"-T": true, "--script": true,
	"-rpath-link": true, "--rpath-link": true,
	"-L": true, "--library-path": true,
	"--version-script": true, "-version-script": true,
}

var linkerPathEqualForms = []string{
	"--script=", "--library-path=",
	"--rpath-link=", "-rpath-link=",
	"--version-script=", "-version-script=",
}

// linkerNonPathArgOptions consume the next linker token but their argument is
// not a build input path (runtime paths, names, sizes, symbols). Keeping that
// distinction avoids turning -rpath $ORIGIN/../lib or -soname libfoo.so into
// host-absolute paths.
var linkerNonPathArgOptions = map[string]bool{
	"-rpath": true, "--rpath": true,
	"-soname": true, "--soname": true, "-h": true,
	"-e": true, "--entry": true,
	"-u": true, "--undefined": true,
	"-z": true, "--dynamic-linker": true,
	"-f": true, "--auxiliary": true,
	"--defsym": true, "--wrap": true,
	"-y": true, "--trace-symbol": true,
	"--exclude-libs": true, "--hash-style": true,
}

var pathFileSuffixes = []string{".c", ".o", ".a", ".ld", ".so", ".S", ".obj", ".lib"}

// ResolveFlagPaths makes the relative paths in C compiler flags absolute against Cwd, since the compile and link commands may run in another directory.
// -rpath operands are runtime search paths (possibly $ORIGIN forms), not build inputs, so they are left as given.
func ResolveFlagPaths(o buildconfig.CompilerOptions, flags []string) ([]string, error) {
	r := flagResolver{o: o}
	out := make([]string, 0, len(flags))
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		if f != "-Xlinker" {
			r.xlinkerPath = false
			r.xlinkerSkip = false
		}
		if !strings.HasPrefix(f, "-Wl,") {
			r.wlPending = wlPendingNone
		}
		if pathValueFlags[f] && i+1 < len(flags) {
			v, err := r.abs(flags[i+1])
			if err != nil {
				return nil, err
			}
			out = append(out, f, v)
			i++
			continue
		}
		if f == "-Xlinker" && i+1 < len(flags) {
			v, err := r.xlinkerValue(flags[i+1])
			if err != nil {
				return nil, err
			}
			out = append(out, f, v)
			i++
			continue
		}
		v, err := r.single(f)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

const (
	wlPendingNone = iota
	wlPendingPath
	wlPendingSkip
)

type flagResolver struct {
	o           buildconfig.CompilerOptions
	xlinkerPath bool
	xlinkerSkip bool
	wlPending   int
}

func (r *flagResolver) abs(p string) (string, error) {
	if p == "" || filepath.IsAbs(p) {
		return p, nil
	}
	return r.o.Abs(p)
}

func (r *flagResolver) xlinkerValue(v string) (string, error) {
	if r.xlinkerSkip {
		r.xlinkerSkip = false
		return v, nil
	}
	if r.xlinkerPath {
		r.xlinkerPath = false
		return r.abs(v)
	}
	if isLinkerAddressFlag(v) {
		return v, nil
	}
	if linkerPathOptions[v] {
		r.xlinkerPath = true
		return v, nil
	}
	if linkerNonPathArgOptions[v] {
		r.xlinkerSkip = true
		return v, nil
	}
	for _, opt := range linkerPathEqualForms {
		if strings.HasPrefix(v, opt) {
			p, err := r.abs(v[len(opt):])
			return opt + p, err
		}
	}
	if ok, out, err := r.linkerJoined(v); ok {
		return out, err
	}
	if !strings.HasPrefix(v, "-") && (hasPathSuffix(v) || strings.ContainsRune(v, filepath.Separator)) {
		return r.abs(v)
	}
	return v, nil
}

func (r *flagResolver) single(f string) (string, error) {
	switch {
	case strings.HasPrefix(f, "-Wl,"):
		return r.wl(f)
	case strings.HasPrefix(f, "@") && len(f) > 1:
		v, err := r.abs(f[1:])
		return "@" + v, err
	case strings.HasPrefix(f, "-"):
		return r.joined(f)
	case hasPathSuffix(f):
		return r.abs(f)
	}
	return f, nil
}

func (r *flagResolver) joined(f string) (string, error) {
	if isLinkerAddressFlag(f) {
		return f, nil
	}
	for _, p := range joinedPathFlags {
		if len(f) > len(p) && strings.HasPrefix(f, p) && f[len(p)] != '=' {
			if p == "-include" && f[len(p)] == '-' {
				continue
			}
			v, err := r.abs(f[len(p):])
			return p + v, err
		}
	}
	return f, nil
}

func isLinkerAddressFlag(f string) bool {
	return strings.HasPrefix(f, "-Ttext") || strings.HasPrefix(f, "-Tdata") || strings.HasPrefix(f, "-Tbss")
}

// linkerJoined resolves short linker options whose path value is attached to
// the option in one token (-Ldir, -Tscript).
func (r *flagResolver) linkerJoined(tok string) (bool, string, error) {
	if isLinkerAddressFlag(tok) {
		return false, tok, nil
	}
	if strings.HasPrefix(tok, "-L") && len(tok) > 2 && tok[2] != '=' {
		v, err := r.abs(tok[2:])
		return true, "-L" + v, err
	}
	if strings.HasPrefix(tok, "-T") && len(tok) > 2 && tok[2] != '=' {
		v, err := r.abs(tok[2:])
		return true, "-T" + v, err
	}
	return false, tok, nil
}

func (r *flagResolver) wl(f string) (string, error) {
	parts := strings.Split(f, ",")
	pending := r.wlPending
	r.wlPending = wlPendingNone
	if len(parts) <= 1 {
		return f, nil
	}
	for i := 1; i < len(parts); i++ {
		tok := parts[i]
		if pending != wlPendingNone {
			if pending == wlPendingPath {
				v, err := r.abs(tok)
				if err != nil {
					return "", err
				}
				parts[i] = v
			}
			pending = wlPendingNone
			continue
		}
		if isLinkerAddressFlag(tok) {
			continue
		}
		if linkerPathOptions[tok] {
			if i+1 < len(parts) {
				v, err := r.abs(parts[i+1])
				if err != nil {
					return "", err
				}
				parts[i+1] = v
				i++
			} else {
				r.wlPending = wlPendingPath
			}
			continue
		}
		if linkerNonPathArgOptions[tok] {
			if i+1 < len(parts) {
				i++
			} else {
				r.wlPending = wlPendingSkip
			}
			continue
		}
		handledEqual := false
		for _, opt := range linkerPathEqualForms {
			if strings.HasPrefix(tok, opt) {
				v, err := r.abs(tok[len(opt):])
				if err != nil {
					return "", err
				}
				parts[i] = opt + v
				handledEqual = true
				break
			}
		}
		if handledEqual {
			continue
		}
		if ok, out, err := r.linkerJoined(tok); ok {
			if err != nil {
				return "", err
			}
			parts[i] = out
		}
	}
	return strings.Join(parts, ","), nil
}

func hasPathSuffix(f string) bool {
	for _, s := range pathFileSuffixes {
		if strings.HasSuffix(f, s) {
			return true
		}
	}
	return false
}
