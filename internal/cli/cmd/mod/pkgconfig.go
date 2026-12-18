package mod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"kigumi/internal/base/fsx"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/native/pkgconfig"
)

func pkgConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pkg-config <package>...",
		Short: "Record pkg-config inputs for Native or Header config declarations",
		Long:  "Record pkg-config compile/link flags and .pc identities. Reference the output with Native { config: \"native/gtk.json\", package: \"gtk\", when: \"linux\" } or Header { path: \"wrapper.h\", package: \"gtk\", config: \"native/gtk.json\" }. Builds validate the recorded inputs without running pkg-config. Rerun this command when an SDK changes.",
		Args:  cobra.MinimumNArgs(1),
		RunE:  runPkgConfig,
	}
	cmd.Flags().String("output", "", "required output JSON path, relative to the module root")
	cmd.Flags().String("program", "pkg-config", "pkg-config executable to run during discovery")
	cmd.Flags().Bool("replace", false, "replace an existing file even if it is not a supported native config")
	cmd.Flags().Bool("static", false, "include private libraries required for static linking")
	cmd.MarkFlagRequired("output")
	return cmd
}

func runPkgConfig(cmd *cobra.Command, names []string) error {
	root, _ := cmd.Flags().GetString("chdir")
	output, _ := cmd.Flags().GetString("output")
	program, _ := cmd.Flags().GetString("program")
	static, _ := cmd.Flags().GetBool("static")
	replace, _ := cmd.Flags().GetBool("replace")
	if output == "" {
		return fmt.Errorf("--output is required; use --output native/gtk.json")
	}
	path := output
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(absoluteRoot, absolutePath)
	if err != nil || !filepath.IsLocal(relative) {
		return fmt.Errorf("--output must stay inside the module root so Native and Header can reference it")
	}
	if _, err := os.Lstat(path); err == nil {
		if !replace {
			if _, err := pkgconfig.Read(path); err != nil {
				return fmt.Errorf("refusing to replace %s; pass --replace to replace it explicitly: %w", path, err)
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
	defer cancel()
	record, err := pkgconfig.Discover(ctx, program, names, static)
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
	fmt.Fprintf(session.NewIO(cmd).Err, "wrote %s; use Native { config: %q } with package and when as needed\n", path, filepath.ToSlash(relative))
	return nil
}
