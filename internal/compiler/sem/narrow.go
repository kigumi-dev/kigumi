package sem

import (
	"slices"

	"kigumi/internal/compiler/syntax"
)

// Narrowing facts live in c.facts, an ordered list of what's known
// about stable places on the current path; branches copy it, joins intersect it.

func (c *checker) snapshotFacts() []NarrowFact { return slices.Clone(c.facts) }

func (c *checker) addFacts(fs []NarrowFact) {
	for _, f := range fs {
		if !slices.Contains(c.facts, f) {
			c.facts = append(c.facts, f)
		}
	}
}

func intersectFacts(a, b []NarrowFact) []NarrowFact {
	var out []NarrowFact
	for _, f := range a {
		if slices.Contains(b, f) {
			out = append(out, f)
		}
	}
	return out
}

// survivingFacts keeps entry facts that the condition's evaluation did not
// invalidate, so an else branch does not resurrect a stale narrowing.
func survivingFacts(entry, after []NarrowFact) []NarrowFact {
	return intersectFacts(entry, after)
}

func (c *checker) stablePlace(n syntax.NodeID) PlaceID {
	id := c.placeOf(n)
	if id == 0 || !c.r.Places[id].Stable {
		return 0
	}
	return id
}

func (c *checker) patternFacts(p syntax.NodeID, place PlaceID) (pos, neg []NarrowFact) {
	if place == 0 {
		return nil, nil
	}
	if c.t.Kind(p) == syntax.PatOr {
		return c.orPatternFacts(p, place)
	}
	info, ok := c.info.Pats[p]
	if !ok || info.Kind != PatVariant || info.Variant == 0 {
		return nil, nil
	}
	pos = []NarrowFact{{Place: place, Kind: FactIs, Variant: info.Variant}}
	if c.allBindings(p) {
		neg = []NarrowFact{{Place: place, Kind: FactIsNot, Variant: info.Variant}}
	}
	return pos, neg
}

// orPatternFacts narrows `A | B` to the union of its alternatives: the
// positive branch rules out every other variant of the scrutinee's ADT, and
// the negative branch rules out each alternative. A positive branch that
// cannot name its alternatives (a wildcard or literal among them) narrows
// nothing, so an inner match cannot be judged exhaustive on a guess.
func (c *checker) orPatternFacts(p syntax.NodeID, place PlaceID) (pos, neg []NarrowFact) {
	typ := c.vars.resolve(c.info.Types[p])
	n := c.r.Types.Node(typ)
	if n.Kind != KNamed || c.r.Entities[n.Ent].Kind != EntType {
		return nil, nil
	}
	alts := c.flattenOr(p)
	in := map[EntityID]bool{}
	narrow := len(alts) > 0
	for _, alt := range alts {
		ent := c.info.Uses[alt]
		if ent == 0 || c.r.Entities[ent].Kind != EntVariant || c.r.Entities[ent].Parent != n.Ent {
			narrow = false
			continue
		}
		in[ent] = true
		if c.allBindings(alt) {
			neg = append(neg, NarrowFact{Place: place, Kind: FactIsNot, Variant: ent})
		}
	}
	if !narrow {
		return nil, neg
	}
	for _, v := range c.r.typeDecl(n.Ent).Variants {
		if !in[v] {
			pos = append(pos, NarrowFact{Place: place, Kind: FactIsNot, Variant: v})
		}
	}
	return pos, neg
}

// flattenOr lists the leaf alternatives of an or-pattern, looking through
// nested `|` groups.
func (c *checker) flattenOr(p syntax.NodeID) []syntax.NodeID {
	var out []syntax.NodeID
	for alt := range c.t.List(p).IDs() {
		if c.t.Kind(alt) == syntax.PatOr {
			out = append(out, c.flattenOr(alt)...)
			continue
		}
		out = append(out, alt)
	}
	return out
}

func (c *checker) allBindings(p syntax.NodeID) bool {
	node := c.t.View(p)
	switch node.Kind() {
	case syntax.PatWildcard, syntax.PatBind:
		return true
	case syntax.PatCtor:
		for s := range node.AsPatCtor().Args().IDs() {
			if !c.allBindings(s) {
				return false
			}
		}
		return true
	case syntax.PatRecord:
		for fv := range node.AsPatRecord().Fields().Views() {
			if sub := fv.AsPatField().Sub().ID(); sub != 0 && !c.allBindings(sub) {
				return false
			}
		}
		return true
	case syntax.PatTuple:
		for s := range c.t.List(p).IDs() {
			if !c.allBindings(s) {
				return false
			}
		}
		return true
	}
	return false
}

func (c *checker) knownVariant(place PlaceID, v EntityID) (is, isNot bool) {
	for _, f := range c.facts {
		if f.Place != place {
			continue
		}
		switch f.Kind {
		case FactIs:
			if f.Variant == v {
				is = true
			} else {
				isNot = true
			}
		case FactIsNot:
			if f.Variant == v {
				isNot = true
			}
		}
	}
	return is, isNot
}

// A diverging branch contributes nothing to the merged facts.
func (c *checker) joinBranches(thenType TypeID, thenFacts []NarrowFact, elseType TypeID, elseFacts []NarrowFact) {
	thenNever := c.vars.resolve(thenType) == TyNever
	elseNever := c.vars.resolve(elseType) == TyNever
	switch {
	case thenNever && elseNever:
		c.facts = intersectFacts(thenFacts, elseFacts)
	case thenNever:
		c.facts = elseFacts
	case elseNever:
		c.facts = thenFacts
	default:
		c.facts = intersectFacts(thenFacts, elseFacts)
	}
}

func (c *checker) noneVariant() EntityID {
	for _, v := range c.r.typeDecl(c.r.Types.optionEnt).Variants {
		if c.r.Entities[v].Name == "None" {
			return v
		}
	}
	return 0
}
