package module

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"kigumi/internal/lang/token"
	buildconfig "kigumi/internal/toolchain/config"
)

func requirementLocation(root SelectionRoot, i int) string {
	if root.Directory == "" {
		return DisplayName(root.Manifest)
	}
	span := requirementSpan(root.Manifest, i)
	return fmt.Sprintf("%s:%d (%s)", filepath.Join(root.Directory, ManifestName), span.Start, DisplayName(root.Manifest))
}

func requirementSpan(mf ModFile, i int) token.Span {
	if i < len(mf.RequireSpans) {
		return mf.RequireSpans[i]
	}
	return token.Span{}
}

func describeSelection(o buildconfig.CompilerOptions, roots []SelectionRoot, members map[string]SelectionRoot, manifests map[manifestKey]ModFile, sel *Selection) error {
	sel.Sources = map[string]SelectedSource{}
	sel.Reachable = map[string][]string{}
	for _, key := range sel.Names() {
		r := sel.Requires[key]
		if member, ok := members[r.Name]; ok {
			sel.Sources[key] = SelectedSource{Kind: "member", Directory: member.Directory, Member: r.Name}
		} else {
			dir, err := CacheDir(o, r)
			if err != nil {
				return err
			}
			sel.Sources[key] = SelectedSource{Kind: "fetched", Directory: dir}
		}
	}
	edges := map[string][]string{}
	appendEdges := func(from, directory string, mf ModFile) {
		for i, r := range mf.Requires {
			edges[from] = append(edges[from], r.Key())
			sel.Edges = append(sel.Edges, DependencyEdge{From: from, Requested: r, File: filepath.Join(directory, ManifestName), Span: requirementSpan(mf, i), Source: sel.Sources[r.Key()]})
		}
	}
	for _, root := range roots {
		appendEdges(root.Manifest.Name, root.Directory, root.Manifest)
	}
	for _, key := range sel.Names() {
		r := sel.Requires[key]
		if member, ok := members[r.Name]; ok {
			if key != r.Name {
				appendEdges(key, member.Directory, member.Manifest)
			}
		} else {
			mf := manifests[manifestKey{key: key, name: r.Name, version: r.Version}]
			appendEdges(key, sel.Sources[key].Directory, mf)
		}
	}
	slices.SortFunc(sel.Edges, func(a, b DependencyEdge) int {
		if c := strings.Compare(a.From, b.From); c != 0 {
			return c
		}
		if a.Span.Start != b.Span.Start {
			return cmp.Compare(a.Span.Start, b.Span.Start)
		}
		return strings.Compare(a.Requested.Key(), b.Requested.Key())
	})
	for _, root := range roots {
		reached := map[string]bool{}
		var visit func(string)
		visit = func(from string) {
			for _, key := range edges[from] {
				if !reached[key] {
					reached[key] = true
					visit(key)
				}
			}
		}
		visit(root.Manifest.Name)
		names := make([]string, 0, len(reached))
		for key := range reached {
			names = append(names, key)
		}
		slices.Sort(names)
		sel.Reachable[root.Manifest.Name] = names
	}
	return nil
}
