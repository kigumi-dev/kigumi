package workspace

import (
	"encoding/json"
	"fmt"

	"kigumi/internal/cli/session"
)

func runList(io session.IO, opts options) error {
	context, err := readContext(opts)
	if err != nil {
		return err
	}
	if opts.json {
		enc := json.NewEncoder(io.Out)
		enc.SetIndent("", "  ")
		return enc.Encode(context)
	}
	for _, member := range context.Members {
		fmt.Fprintf(io.Out, "%s\t%s\n", member.Path, member.Name)
	}
	return nil
}
