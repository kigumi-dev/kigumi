package cheader

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func confineIncludes(opts Options) error {
	if opts.Root == "" {
		return nil
	}
	run := opts.UserDepRun
	if run == nil {
		run = func(zigPath, target, headerPath string) ([]string, error) {
			return runZigDepsWithFlags("-MM", zigPath, target, headerPath, opts.CFlags)
		}
	}
	deps, err := run(opts.ZigPath, opts.Target, opts.HeaderPath)
	if err != nil {
		return fmt.Errorf("discovering %s's includes: %w", opts.HeaderPath, err)
	}
	var roots []string
	for _, root := range append([]string{opts.Root}, opts.IncludeRoots...) {
		real, err := opts.realPath(root)
		if err != nil {
			return err
		}
		roots = append(roots, real)
	}
	outside := func(d string) error {
		return fmt.Errorf("%s includes %s, which is outside the module directory %s", opts.HeaderPath, d, opts.Root)
	}
	for _, d := range append([]string{opts.HeaderPath}, deps...) {
		real, err := opts.realPath(d)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if !underIncludeRoots(roots, real) {
			return outside(d)
		}
	}
	return nil
}

func (o Options) realPath(p string) (string, error) {
	if o.Abs != nil {
		abs, err := o.Abs(p)
		if err != nil {
			return "", err
		}
		p = abs
	}
	return filepath.EvalSymlinks(p)
}

func underIncludeRoots(roots []string, path string) bool {
	for _, root := range roots {
		if rel, err := filepath.Rel(root, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
