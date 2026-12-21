package mod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kigumi/internal/base/fsx"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/native/pkgconfig"
)

func runPkgConfig(io session.IO, opts pkgConfigOptions) error {
	if opts.output == "" {
		return fmt.Errorf("--output is required; use --output native/gtk.json")
	}
	compiler := session.CompilerOptions()
	path := opts.output
	if !filepath.IsAbs(path) {
		path = filepath.Join(opts.root, path)
	}
	absoluteRoot, err := compiler.Abs(opts.root)
	if err != nil {
		return err
	}
	absolutePath, err := compiler.Abs(path)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(absoluteRoot, absolutePath)
	if err != nil || !filepath.IsLocal(relative) {
		return fmt.Errorf("--output must stay inside the module root so Native and Header can reference it")
	}
	if _, err := os.Lstat(path); err == nil {
		if !opts.replace {
			if _, err := pkgconfig.Read(path); err != nil {
				return fmt.Errorf("refusing to replace %s; pass --replace to replace it explicitly: %w", path, err)
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	ctx, cancel := context.WithTimeout(opts.ctx, 30*time.Second)
	defer cancel()
	record, err := pkgconfig.Discover(ctx, pkgconfig.Options{
		LookPath:  func(name string) (string, error) { return session.LookPath(compiler, name) },
		Abs:       compiler.Abs,
		LookupEnv: os.LookupEnv,
	}, opts.program, opts.names, opts.static)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := fsx.WriteFileAtomic(path, append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(io.Err, "wrote %s; use Native { config: %q } with package and when as needed\n", path, filepath.ToSlash(relative))
	return nil
}
