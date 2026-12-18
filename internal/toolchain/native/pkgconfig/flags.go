package pkgconfig

import (
	"fmt"
	"path/filepath"
	"strings"

	"kigumi/internal/toolchain/module"
)

type ParsedFlags struct {
	Include, Search, FrameworkSearch []string
	Libraries, Frameworks            []string
	Sysroot                          string
}

func Flags(args []string, linker bool) (ParsedFlags, error) {
	var p ParsedFlags
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := func(prefix string) (string, error) {
			v := strings.TrimPrefix(arg, prefix)
			if v == "" {
				i++
				if i >= len(args) {
					return "", fmt.Errorf("pkg-config option %q needs a value", arg)
				}
				v = args[i]
			}
			if v == "" || strings.ContainsRune(v, 0) {
				return "", fmt.Errorf("invalid pkg-config value for %q", arg)
			}
			return v, nil
		}
		path := func(prefix string, dest *[]string) error {
			v, err := value(prefix)
			if err != nil {
				return err
			}
			if !filepath.IsAbs(v) {
				return fmt.Errorf("pkg-config path %q must be absolute; fix the .pc file and regenerate the native config", v)
			}
			*dest = append(*dest, v)
			return nil
		}
		var err error
		switch {
		case strings.HasPrefix(arg, "-I"):
			err = path("-I", &p.Include)
		case strings.HasPrefix(arg, "-isystem"):
			err = path("-isystem", &p.Include)
		case strings.HasPrefix(arg, "-D"):
			var define string
			define, err = value("-D")
			if err == nil && !validDefine(define) {
				err = fmt.Errorf("invalid pkg-config define %q", define)
			}
		case strings.HasPrefix(arg, "-L") && linker:
			err = path("-L", &p.Search)
		case strings.HasPrefix(arg, "-F"):
			err = path("-F", &p.FrameworkSearch)
		case strings.HasPrefix(arg, "-l") && linker:
			var name string
			name, err = value("-l")
			if err == nil && !validName(name) {
				err = fmt.Errorf("unsupported pkg-config library name %q", name)
			}
			p.Libraries = append(p.Libraries, name)
		case arg == "-framework" && linker:
			var name string
			name, err = value("-framework")
			if err == nil && !validName(name) {
				err = fmt.Errorf("unsupported pkg-config framework %q", name)
			}
			p.Frameworks = append(p.Frameworks, name)
		case arg == "-isysroot" || arg == "--sysroot" || strings.HasPrefix(arg, "--sysroot="):
			prefix := arg
			if strings.HasPrefix(arg, "--sysroot=") {
				prefix = "--sysroot="
			}
			var roots []string
			err = path(prefix, &roots)
			if err == nil {
				if p.Sysroot != "" && p.Sysroot != roots[0] {
					err = fmt.Errorf("conflicting pkg-config sysroots")
				}
				p.Sysroot = roots[0]
			}
		case linker && (strings.HasPrefix(arg, "-Wl,-rpath,") || strings.HasPrefix(arg, "-Wl,-rpath=")):
			v := arg[len("-Wl,-rpath,"):]
			if v == "" || strings.ContainsAny(v, ",\x00\n\r") {
				err = fmt.Errorf("unsupported pkg-config rpath %q", arg)
			}
		case module.ValidNativeFlag(arg):
		default:
			err = fmt.Errorf("unsupported pkg-config argument %q; record paths through include/library options and use supported standalone Native flags", arg)
		}
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

func validDefine(s string) bool {
	name, _, _ := strings.Cut(s, "=")
	if name == "" {
		return false
	}
	for i, c := range name {
		if c != '_' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func validName(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') && !strings.ContainsRune("_.+-", c) {
			return false
		}
	}
	return true
}
