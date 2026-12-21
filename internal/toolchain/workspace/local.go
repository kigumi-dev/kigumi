package workspace

import (
	"fmt"
	"os"
	"path/filepath"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/module"
)

func (c *ResolutionContext) checkLocalSettings(opts Options) error {
	roots := []string{c.Root}
	for _, member := range c.Members {
		roots = append(roots, member.Directory)
	}
	checked := map[string]bool{}
	missing := map[string]bool{}
	for _, root := range roots {
		vendor := filepath.Join(root, module.VendorDirName, module.VendorFileName)
		if _, err := os.Stat(vendor); err == nil {
			return fmt.Errorf("workspace mode does not support %s; use the module independently without workspace selection", vendor)
		} else if !os.IsNotExist(err) {
			return err
		}
		if opts.NoLocal {
			continue
		}
		for dir := root; withinRoot(c.Root, dir); dir = filepath.Dir(dir) {
			file := filepath.Join(dir, module.LocalName)
			if checked[file] {
				break
			}
			if missing[file] {
				if dir == c.Root {
					break
				}
				continue
			}
			src, err := readFile(c.overlay, file)
			if os.IsNotExist(err) {
				missing[file] = true
				if dir == c.Root {
					break
				}
				continue
			}
			if err != nil {
				return err
			}
			checked[file] = true
			f := token.NewFile(file, src)
			local, ds := module.ParseLocal(f, dir)
			if len(ds) > 0 {
				return fmt.Errorf("%s", diag.RenderAll(f, ds))
			}
			if len(local.Replaces) > 0 {
				return fmt.Errorf("workspace member selection conflicts with Replace records in %s; use --no-local to ignore mod.local.kg", file)
			}
			break
		}
	}
	return nil
}
