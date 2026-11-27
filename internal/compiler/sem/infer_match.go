package sem

import "kigumi/internal/compiler/syntax"

func (c *checker) synthMatch(n syntax.NodeID, want TypeID) TypeID {
	m := c.t.View(n).AsMatch()
	subject := m.Scrutinee().ID()
	valuePos := c.stmtPos != n
	scrutinee := c.synth(subject)
	if c.r.Types.Kind(c.vars.resolve(scrutinee)) == KUntyped {
		scrutinee = c.adopt(c.literalNode(subject), defaultOf(c.vars.resolve(scrutinee)))
	}
	arms := m.Arms().AppendIDs(nil)
	var bodies []syntax.NodeID
	var types []TypeID
	entry := c.snapshotFacts()
	base := entry
	c.info.Narrow[n] = entry
	place := c.factPlace(subject)
	var excluded []NarrowFact
	excludedSeen := map[NarrowFact]bool{}
	var joined []NarrowFact
	live := 0
	scrutineeRp := c.restrictedAliasOf(subject)
	once := c.onceBegin()
	for _, arm := range arms {
		s := matchArm(c.t, arm)
		saved := c.scope
		c.facts = append(c.facts[:0], base...)
		// The excluded facts are the same prefix every arm, so append them
		// directly: addFacts would dedupe each of them against the whole list,
		// making an N-arm match O(N³).
		c.facts = append(c.facts, excluded...)
		c.pushScope(ScopeArm, arm)
		c.checkPatternOn(s.Pattern, subject, scrutinee, false, c.scope)
		c.taintPatternBindings(s.Pattern, scrutineeRp)
		pos, neg := c.patternFacts(s.Pattern, place)
		c.addFacts(pos)
		if s.Guard != 0 {
			c.branch++
			gp, _ := c.condFacts(s.Guard)
			c.branch--
			c.addFacts(gp)
			base = survivingFacts(base, c.facts)
		} else {
			for _, f := range neg {
				if excludedSeen[f] {
					continue
				}
				excludedSeen[f] = true
				excluded = append(excluded, f)
			}
		}
		t := c.checkBranch(n, s.Body, want, valuePos)
		c.onceArm(once, t)
		c.popScope(saved)
		if c.vars.resolve(t) != TyNever {
			if live == 0 {
				joined = c.snapshotFacts()
			} else {
				joined = intersectFacts(joined, c.facts)
			}
			live++
		}
		bodies = append(bodies, s.Body)
		types = append(types, t)
	}
	c.onceEnd(once, false)
	// A temporary scrutinee belongs to the arms' scope; MIR releases it after
	// the pattern copies out what it binds, so the parts no binding takes drop
	// here even though no local names them.
	if c.pathMode(subject) == pathTemp {
		st := c.scrutineeOf(scrutinee)
		for _, arm := range arms {
			c.dropUnboundPattern(matchArm(c.t, arm).Pattern, st)
		}
	}
	c.facts = base
	c.checkMatch(n, subject, c.scrutineeOf(scrutinee), arms)
	if live > 0 && c.info.Matches[n].Exhaustive {
		c.facts = joined
	}
	return c.branchResult(want, valuePos, bodies, types)
}
