package sem

import (
	"slices"
	"sort"
	"strings"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/diag"
)

// Candidate must be within an edit distance of a third of name's length
// (one for short names); ties go to the alphabetically first candidate.
func suggest(name string, candidates []string) string {
	limit := max(1, len(name)/3)
	best, bestDist := "", limit+1
	sort.Strings(candidates)
	for _, c := range candidates {
		short := len([]rune(name)) < 3
		if c == name || c == "" || c[0] == '$' || short && !strings.EqualFold(name, c) {
			continue
		}
		d := editDistance(name, c)
		if short {
			d = 0
		}
		if d < bestDist {
			best, bestDist = c, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

func (c *checker) visibleNames() []string {
	var out []string
	for s := c.scope; s != 0; s = c.r.Scopes[s].Parent {
		for name := range c.r.Scopes[s].Names {
			out = append(out, name)
		}
	}
	return out
}

type memberUse uint8

const (
	valueMember memberUse = iota
	associatedMember
	recordField
)

func (c *checker) memberNames(ent EntityID, use memberUse) []string {
	r := c.r
	if ent == 0 || r.Entities[ent].Kind != EntType {
		return nil
	}
	info := r.typeDecl(ent)
	var out []string
	visible := func(id EntityID) bool {
		e := r.Entities[id]
		return e.Pkg == 0 || r.visibleFrom(e.Vis, r.packageOf(c.f))
	}
	if use != recordField {
		for name, set := range info.Members {
			for _, m := range c.visibleMembers(set) {
				if visible(m) && (r.Fn(m).Recv == RecvNone) == (use == associatedMember) {
					out = append(out, name)
					break
				}
			}
		}
	}
	if use != associatedMember {
		for _, f := range info.Fields {
			if visible(f) {
				out = append(out, r.Entities[f].Name)
			}
		}
	} else {
		for _, v := range info.Variants {
			if visible(v) {
				out = append(out, r.Entities[v].Name)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (c *checker) errSuggest(n syntax.NodeID, code Code, name string, candidates []string, args ...any) {
	c.errSuggestHelp(n, code, name, candidates, "", args...)
}

func (c *checker) errSuggestHelp(n syntax.NodeID, code Code, name string, candidates []string, help string, args ...any) {
	d, ok := c.r.diagAt(c.f, n, code, args...)
	if !ok {
		return
	}
	if help != "" {
		d = d.WithHelp(help)
	}
	if code.Num == cMemberNotFound.Num {
		switch name {
		case "display":
			d = d.WithHelp(c.displayMissingHelp(args))
		case "toString":
			if help := c.interpolationMethodHelp(args); help != "" {
				c.r.emitDiag(c.f, d.WithHelp(help))
				return
			}
		}
	}
	if alt := suggest(name, candidates); alt != "" {
		d = d.WithHelp("did you mean `" + alt + "`?")
		d.Fixes = append(d.Fixes, c.r.replaceFix(c.f, n, "replace with `"+alt+"`", alt))
	}
	c.r.emitDiag(c.f, d)
}

func (r *Result) replaceFix(f FileID, n syntax.NodeID, title, text string) diag.Fix {
	span := r.Files[f].span(n)
	node := r.tree(f).View(n)
	if node.Kind() == syntax.MemberExpr || node.Kind() == syntax.FieldInit {
		span = node.Tok().Span()
	}
	return diag.Fix{Title: title, Loc: r.loc(f, span), NewText: text}
}

func (r *Result) namedEnt(t TypeID) EntityID {
	if n := r.Types.Node(t); n.Kind == KNamed {
		return n.Ent
	}
	return 0
}
