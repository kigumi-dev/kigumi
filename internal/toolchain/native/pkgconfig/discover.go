package pkgconfig

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

var environmentNames = []string{"PKG_CONFIG_PATH", "PKG_CONFIG_LIBDIR", "PKG_CONFIG_SYSROOT_DIR", "PKG_CONFIG_TOP_BUILD_DIR", "PKG_CONFIG_SYSTEM_INCLUDE_PATH", "PKG_CONFIG_SYSTEM_LIBRARY_PATH"}

type Options struct {
	LookPath  func(string) (string, error)
	Abs       func(string) (string, error)
	LookupEnv func(string) (string, bool)
}

type discovery struct {
	ctx     context.Context
	program string
	env     []string
}

func Discover(ctx context.Context, opts Options, program string, names []string, static bool) (Record, error) {
	r := Record{SchemaVersion: SchemaVersion, Names: names, Static: static, Environment: map[string]string{}}
	for _, name := range names {
		if !validName(name) {
			return r, fmt.Errorf("invalid pkg-config package %q; pass package names without options or version expressions", name)
		}
	}
	if opts.LookPath == nil || opts.Abs == nil {
		return r, fmt.Errorf("pkg-config discovery needs a program lookup and a path resolver")
	}
	resolved, err := opts.LookPath(program)
	if err != nil {
		return r, err
	}
	resolved, err = opts.Abs(resolved)
	if err != nil {
		return r, err
	}
	digest, err := Digest(resolved)
	if err != nil {
		return r, err
	}
	r.Tool = Input{Path: resolved, Digest: digest}
	d := discovery{ctx: ctx, program: resolved, env: []string{"LANG=C", "LC_ALL=C", "PKG_CONFIG_DISABLE_UNINSTALLED=1", "PKG_CONFIG_ALLOW_SYSTEM_CFLAGS=1", "PKG_CONFIG_ALLOW_SYSTEM_LIBS=1"}}
	lookupEnv := opts.LookupEnv
	if lookupEnv == nil {
		lookupEnv = func(string) (string, bool) { return "", false }
	}
	if value, ok := lookupEnv("PATH"); ok {
		d.env = append(d.env, "PATH="+value)
	}
	for _, name := range environmentNames {
		if value, ok := lookupEnv(name); ok {
			r.Environment[name] = value
			d.env = append(d.env, name+"="+value)
		}
	}
	if r.ToolVersion, err = d.run("--version"); err != nil {
		return r, err
	}
	pending := append([]string{}, names...)
	seen := map[string]bool{}
	pathQuery := d.supportsPath()
	for len(pending) > 0 {
		name := pending[0]
		pending = pending[1:]
		if seen[name] {
			continue
		}
		seen[name] = true
		if !validName(name) {
			return r, fmt.Errorf("invalid required pkg-config package %q", name)
		}
		version, err := d.run("--modversion", name)
		if err != nil {
			return r, err
		}
		path := ""
		if pathQuery {
			resolved, err := d.run("--path", name)
			if err != nil {
				return r, err
			}
			path = strings.TrimSpace(resolved)
			if path == "" || strings.ContainsAny(path, "\r\n") || !filepath.IsAbs(path) {
				return r, fmt.Errorf("pkg-config returned an invalid resolved pc path for %q", name)
			}
		} else {
			dir, err := d.run("--variable=pcfiledir", name)
			if err != nil {
				return r, err
			}
			if !filepath.IsAbs(dir) {
				return r, fmt.Errorf("pkg-config returned no absolute pcfiledir for %q", name)
			}
			path = filepath.Join(dir, name+".pc")
			if _, err := os.Stat(path); os.IsNotExist(err) {
				if decoded, err := words(dir); err == nil && len(decoded) == 1 && filepath.IsAbs(decoded[0]) {
					path = filepath.Join(decoded[0], name+".pc")
				}
			}
		}
		digest, err := Digest(path)
		if err != nil {
			return r, fmt.Errorf("record pkg-config input for %q: %w", name, err)
		}
		r.Packages = append(r.Packages, Package{Name: name, Version: version, Input: Input{Path: path, Digest: digest}})
		for _, option := range []string{"--print-requires", "--print-requires-private"} {
			required, err := d.run(option, name)
			if err != nil {
				return r, err
			}
			for _, line := range strings.Split(required, "\n") {
				if fields := strings.Fields(line); len(fields) > 0 {
					pending = append(pending, fields[0])
				}
			}
		}
	}
	sort.Slice(r.Packages, func(i, j int) bool { return r.Packages[i].Name < r.Packages[j].Name })
	for _, query := range []struct {
		option string
		output *[]string
	}{{"--cflags", &r.CFlags}, {"--libs", &r.LDFlags}} {
		args := []string{query.option}
		if static {
			args = append(args, "--static")
		}
		args = append(args, names...)
		result, err := d.run(args...)
		if err != nil {
			return r, err
		}
		*query.output, err = words(result)
		if err != nil {
			return r, err
		}
		if _, err := Flags(*query.output, query.option == "--libs"); err != nil {
			return r, err
		}
	}
	return r, r.Verify()
}

func (d discovery) supportsPath() bool {
	help, err := d.run("--help")
	if err != nil {
		return false
	}
	for _, field := range strings.Fields(help) {
		if field == "--path" {
			return true
		}
	}
	return false
}

func (d discovery) run(args ...string) (string, error) {
	cmd := exec.CommandContext(d.ctx, d.program, append([]string{"--print-errors"}, args...)...)
	cmd.Env = d.env
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("pkg-config %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}
