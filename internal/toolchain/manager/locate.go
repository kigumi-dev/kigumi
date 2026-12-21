package manager

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kigumi/internal/toolchain/module"
)

// valueFlags lists CLI flags that consume the next argument.
var valueFlags = map[string]bool{
	"alias": true, "allocator": true, "attr": true, "baseline": true,
	"blocking-executor": true, "candidate": true, "chdir": true, "color": true,
	"command": true, "directory": true, "filter": true, "fn": true, "format": true,
	"guard": true, "link": true, "member": true, "out-dir": true, "output": true,
	"profile": true, "secret": true, "stack-budget-kib": true, "stack-profile": true,
	"std": true, "suite-timeout": true, "sys": true, "tag": true, "target": true,
	"timeout": true, "url": true, "workspace": true, "write-baseline": true,
}

var targetCommands = map[string]bool{
	"build": true, "check": true, "doc": true, "doctor": true, "emit-c-header": true,
	"emit-schema": true, "expand": true, "explain": true, "fmt": true, "get": true, "lint": true,
	"lsp": true, "parse": true, "run": true, "schema": true, "test": true,
}

var knownCommands = map[string]bool{
	"build": true, "check": true, "doc": true, "doctor": true, "emit-c-header": true,
	"emit-schema": true, "expand": true, "explain": true, "fmt": true, "get": true, "help": true,
	"lint": true, "lsp": true, "mod": true, "parse": true, "repl": true,
	"run": true, "schema": true, "test": true, "toolchain": true, "version": true, "workspace": true,
}

type invocation struct {
	start     string
	command   string
	unknown   bool
	help      bool
	workspace string
	targets   []string
	offline   bool
}

func parseInvocation(args []string, base string) (invocation, error) {
	if base == "" || !filepath.IsAbs(base) {
		return invocation{}, fmt.Errorf("manager Options.Cwd must be an absolute path")
	}
	inv := invocation{start: base}
	args = args[1:]
	positional := func(a string) (stop bool) {
		if inv.command == "" {
			inv.command = a
			if !knownCommands[a] && !strings.HasSuffix(a, ".kg") {
				inv.unknown = true
			}
			// A bare script path owns every following argument as script argv.
			return !knownCommands[a] && strings.HasSuffix(a, ".kg")
		}
		if targetCommands[inv.command] {
			inv.targets = append(inv.targets, a)
			// Script argv after a run target is never kigumi's own flags.
			return inv.command == "run"
		}
		return false
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if a == "--help" || a == "-h" || a == "--version" {
			inv.help = true
			continue
		}
		if strings.HasPrefix(a, "--") {
			name, value, hasValue := strings.Cut(strings.TrimPrefix(a, "--"), "=")
			switch name {
			case "offline":
				if !hasValue || value == "true" {
					inv.offline = true
				}
			case "workspace":
				if !hasValue && i+1 < len(args) {
					i++
					value = args[i]
					hasValue = true
				}
				if hasValue {
					inv.workspace = value
				}
			case "chdir", "directory":
				if !hasValue && i+1 < len(args) {
					i++
					value = args[i]
					hasValue = true
				}
				if hasValue {
					inv.start = argsValue(base, value)
				}
			default:
				if valueFlags[name] && !hasValue && i+1 < len(args) {
					i++
				}
			}
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			short := a[1:]
			if len(short) > 0 {
				switch short[0] {
				case 'C', 'o':
					value := short[1:]
					if strings.HasPrefix(value, "=") {
						value = value[1:]
					}
					if value == "" && i+1 < len(args) {
						i++
						value = args[i]
					}
					if short[0] == 'C' && value != "" {
						inv.start = argsValue(base, value)
					}
				case 'c':
					if len(short) == 1 && i+1 < len(args) {
						i++
					}
				}
			}
			continue
		}
		if positional(a) {
			break
		}
	}
	return inv, nil
}

func (inv invocation) skipped() bool {
	return inv.help || inv.unknown || inv.command == "" || inv.command == "help"
}

func locateManifest(args []string, opts Options) (string, bool, error) {
	inv, err := parseInvocation(args, opts.Cwd)
	if err != nil {
		return "", false, err
	}
	return inv.locate()
}

func (inv invocation) locate() (string, bool, error) {
	if inv.workspace != "" {
		path := argsValue(inv.start, inv.workspace)
		if _, err := os.Stat(path); err != nil {
			return "", false, nil
		}
		return path, true, nil
	}
	if inv.command == "workspace" {
		if path, ok := walkNamedManifest(inv.start, module.WorkspaceFileName); ok {
			return path, true, nil
		}
		return "", false, nil
	}
	if inv.command != "" && !knownCommands[inv.command] && strings.HasSuffix(inv.command, ".kg") {
		return inv.manifestForTarget(argsValue(inv.start, inv.command))
	}
	for _, raw := range inv.targets {
		path := argsValue(inv.start, raw)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		found, ok, err := inv.manifestForTarget(path)
		if err != nil {
			return "", false, err
		}
		if ok {
			return found, true, nil
		}
	}
	if path, ok := walkNamedManifest(inv.start, module.ManifestName); ok {
		return path, true, nil
	}
	return "", false, nil
}

func (inv invocation) manifestForTarget(path string) (string, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false, nil
	}
	if info.IsDir() {
		path, ok := walkNamedManifest(path, module.ManifestName)
		return path, ok, nil
	}
	base := filepath.Base(path)
	if base == module.ManifestName || base == module.WorkspaceFileName {
		return path, true, nil
	}
	if strings.HasSuffix(base, ".kg") {
		if root, ok := module.FindModuleRoot(filepath.Dir(path)); ok {
			return filepath.Join(root, module.ManifestName), true, nil
		}
		return path, true, nil
	}
	return "", false, nil
}

func argsValue(base, value string) string {
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Clean(filepath.Join(base, value))
}

func walkNamedManifest(start, name string) (string, bool) {
	for dir := start; ; dir = filepath.Dir(dir) {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return path, true
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
	}
}
