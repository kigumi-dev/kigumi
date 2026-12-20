package version

import (
	"encoding/json"
	"fmt"
	"time"

	"kigumi/internal/cli/session"
	toolchain "kigumi/internal/toolchain/version"
)

type info struct {
	Release    string `json:"release"`
	Commit     string `json:"commit"`
	CommitTime string `json:"commitTime"`
	Dirty      bool   `json:"dirty"`
	GoVersion  string `json:"goVersion"`
	Compat     string `json:"compat"`
	Display    string `json:"display"`
}

func run(io session.IO, opts options) error {
	p := toolchain.Current()
	if !opts.json {
		line := p.Label()
		if p.Tag != "" {
			line += " " + p.Tag
		}
		_, err := fmt.Fprintln(io.Out, line)
		return err
	}
	out := info{Release: p.Release, Commit: p.Commit, Dirty: p.Dirty, GoVersion: p.GoVersion, Compat: p.Compat, Display: p.Label()}
	if !p.CommitTime.IsZero() {
		out.CommitTime = p.CommitTime.Format(time.RFC3339)
	}
	return json.NewEncoder(io.Out).Encode(out)
}
