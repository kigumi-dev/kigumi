package syntax

import (
	"hash/maphash"
	"slices"
)

// Fork returns a tree that shares t's node, token and source arrays but owns
// its slice headers and file header, so the fork may be stamped and grown
// without touching t.
func (t *Tree) Fork() *Tree {
	f := *t.File
	n := *t
	n.File = &f
	n.Toks = slices.Clip(t.Toks)
	n.nodes = slices.Clip(t.nodes)
	n.extra = slices.Clip(t.extra)
	n.Diags = slices.Clip(t.Diags)
	if t.sealed {
		// Every span is known and a known one is never rewritten, so the fork may share the caches; growth reallocates them.
		n.spanCache, n.spanKnown = slices.Clip(t.spanCache), slices.Clip(t.spanKnown)
	} else {
		n.spanCache, n.spanKnown = slices.Clone(t.spanCache), slices.Clone(t.spanKnown)
	}
	n.interp = nil
	n.sealed = false
	n.baseNodes, n.baseExtra = len(t.nodes), len(t.extra)
	return &n
}

// AdoptGrowth gives t the nodes a fork of its source grew, so t reads as that fork does; false when t is not an ungrown tree of the same base.
func (t *Tree) AdoptGrowth(from *Tree) bool {
	if t.sealed || len(t.Toks) != len(from.Toks) {
		return false
	}
	if len(t.nodes) == len(from.nodes) && len(t.extra) == len(from.extra) {
		return true
	}
	if len(t.nodes) != from.baseNodes || len(t.extra) != from.baseExtra || !from.sealed {
		return false
	}
	t.nodes = append(slices.Clip(t.nodes), from.nodes[from.baseNodes:]...)
	t.extra = append(slices.Clip(t.extra), from.extra[from.baseExtra:]...)
	t.spanCache, t.spanKnown = slices.Clip(from.spanCache), slices.Clip(from.spanKnown)
	return true
}

// Seal fills every cache a reader would otherwise write and makes the tree
// reject further growth, so any number of goroutines may read it.
func (t *Tree) Seal() {
	for id := range t.nodes {
		t.Span(NodeID(id))
	}
	t.sealed = true
}

// Sealed reports a tree that rejects growth.
func (t *Tree) Sealed() bool { return t.sealed }

func (t *Tree) mustGrow() {
	if t.sealed {
		panic("syntax: a sealed tree cannot grow")
	}
}

// interpCache is the parser's interpolation cache; a sealed tree is read concurrently, so it recomputes instead of writing the cache.
func (t *Tree) interpCache() map[int]interpInfo {
	if t.sealed {
		return nil
	}
	return t.interp
}

// Size counts what a tree holds, so a checksum notices growth.
func (t *Tree) Size() int { return len(t.nodes) + len(t.extra) + len(t.Toks) }

// Digest hashes the tree's nodes, extra words, tokens and file, so a check of a shared tree can notice a write.
func (t *Tree) Digest() uint64 {
	var h maphash.Hash
	h.SetSeed(digestSeed)
	for _, n := range t.nodes {
		maphash.WriteComparable(&h, n)
	}
	for _, x := range t.extra {
		maphash.WriteComparable(&h, x)
	}
	for _, tk := range t.Toks {
		maphash.WriteComparable(&h, tk)
	}
	maphash.WriteComparable(&h, t.Root)
	h.WriteString(t.File.Name)
	h.WriteString(t.File.DisplayName)
	h.Write(t.File.Src)
	maphash.WriteComparable(&h, t.File.ID)
	return h.Sum64()
}

var digestSeed = maphash.MakeSeed()
