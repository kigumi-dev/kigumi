package doc

import (
	"sort"
	"strings"
)

type navItemView struct {
	Label    string
	Path     string
	Href     string
	Search   string
	Current  bool
	Count    int
	Children []navItemView
}

type navTrieNode struct {
	segment string
	path    string
	pkg     bool
	kids    map[string]*navTrieNode
	order   []string
}

// navTreeView builds the nested package tree used by the sidebar. Every node
// carries the full package path for search, and only package nodes have hrefs.
func navTreeView(paths []string, outPaths map[string]string, selfOutDir, current string) []navItemView {
	root := &navTrieNode{kids: map[string]*navTrieNode{}}
	for _, p := range paths {
		cur := root
		segs := strings.Split(p, "/")
		for i, seg := range segs {
			child := cur.kids[seg]
			if child == nil {
				child = &navTrieNode{segment: seg, path: strings.Join(segs[:i+1], "/"), kids: map[string]*navTrieNode{}}
				cur.kids[seg] = child
				cur.order = append(cur.order, seg)
			}
			cur = child
		}
		cur.pkg = true
	}
	var build func(*navTrieNode) navItemView
	build = func(n *navTrieNode) navItemView {
		sort.Strings(n.order)
		v := navItemView{
			Label:   n.segment,
			Path:    n.path,
			Search:  strings.ToLower(n.path),
			Current: n.pkg && n.path == current,
		}
		if n.pkg {
			v.Href = relHref(selfOutDir, outPaths[n.path])
			v.Count = 1
		}
		for _, seg := range n.order {
			child := build(n.kids[seg])
			v.Count += child.Count
			v.Children = append(v.Children, child)
		}
		if len(v.Children) > 0 {
			v.Label += "/"
		}
		return v
	}
	sort.Strings(root.order)
	out := make([]navItemView, 0, len(root.order))
	for _, seg := range root.order {
		out = append(out, build(root.kids[seg]))
	}
	return out
}
