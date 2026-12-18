package workspace

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
	workspaceconfig "kigumi/internal/toolchain/workspace"
)

func verifyCommand() *cobra.Command {
	return &cobra.Command{Use: "verify", Short: "Verify the shared lock and cached external dependencies", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		ctx, err := readContext(cmd)
		if err != nil {
			return err
		}
		sel, err := ctx.Resolve(session.CompilerOptions())
		if err != nil {
			return err
		}
		for _, key := range sel.Names() {
			source := sel.Sources[key]
			if source.Kind == "member" {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: workspace member (mutable)\n", key)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "%s %s: ok\n", key, sel.Requires[key].Version)
			}
		}
		fmt.Fprintln(cmd.OutOrStdout(), "workspace lock: ok")
		return nil
	}}
}

func graphCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "graph", Short: "Show shared selections and each member's reachable dependencies", Args: cobra.NoArgs, RunE: runGraph}
	cmd.Flags().Bool("json", false, "print selected sources and declared dependency edges as JSON")
	return cmd
}

type graphNode struct {
	Key     string                `json:"key"`
	Name    string                `json:"name"`
	Version string                `json:"version,omitempty"`
	Commit  string                `json:"commit,omitempty"`
	Source  module.SelectedSource `json:"source"`
}

type graphReport struct {
	FormatVersion int                                `json:"formatVersion"`
	Context       *workspaceconfig.ResolutionContext `json:"context"`
	Selected      []graphNode                        `json:"selected"`
	Reachable     map[string][]string                `json:"reachable"`
	Edges         []graphEdge                        `json:"edges"`
}

type graphEdge struct {
	From      string                `json:"from"`
	Key       string                `json:"key"`
	Name      string                `json:"name"`
	Requested string                `json:"requested"`
	Alias     string                `json:"alias,omitempty"`
	URL       string                `json:"url,omitempty"`
	File      string                `json:"file"`
	Start     uint32                `json:"start"`
	End       uint32                `json:"end"`
	Source    module.SelectedSource `json:"source"`
}

func runGraph(cmd *cobra.Command, _ []string) error {
	ctx, err := readContext(cmd)
	if err != nil {
		return err
	}
	sel, err := ctx.Resolve(session.CompilerOptions())
	if err != nil {
		return err
	}
	report := graphReport{FormatVersion: 1, Context: ctx, Reachable: sel.Reachable, Edges: []graphEdge{}, Selected: []graphNode{}}
	for _, edge := range sel.Edges {
		r := edge.Requested
		report.Edges = append(report.Edges, graphEdge{From: edge.From, Key: r.Key(), Name: r.Name, Requested: r.Version, Alias: r.Alias, URL: r.URL, File: edge.File, Start: uint32(edge.Span.Start), End: uint32(edge.Span.End), Source: edge.Source})
	}
	for _, key := range sel.Names() {
		r := sel.Requires[key]
		node := graphNode{Key: key, Name: r.Name, Source: sel.Sources[key]}
		if node.Source.Kind == "fetched" {
			node.Version = r.Version
			node.Commit = r.Revision.Commit.String()
		}
		report.Selected = append(report.Selected, node)
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	if jsonOutput {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	for _, member := range ctx.Members {
		for _, key := range sel.Reachable[member.Name] {
			source := sel.Sources[key]
			if source.Kind == "member" {
				fmt.Fprintf(cmd.OutOrStdout(), "%s -> %s (workspace)\n", member.Name, key)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "%s -> %s %s\n", member.Name, key, sel.Requires[key].Version)
			}
		}
	}
	return nil
}
