package sem

import (
	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/universe"
)

type memberFieldKind uint8

const (
	memberFieldNamed memberFieldKind = iota
	memberFieldTupleIndex
	memberFieldTupleOutOfRange
	memberFieldNumericNotTuple
	memberFieldBadNumeric
)

type memberFieldMatch struct {
	kind  memberFieldKind
	field EntityID
	name  string
	arity int
}

func memberNameIsNumeric(name string) bool {
	return len(name) > 0 && name[0] >= '0' && name[0] <= '9'
}

func (r *Result) tupleArity(owner EntityID) (int, bool) {
	for n := universe.TupleMin; n <= universe.TupleMax; n++ {
		if r.Types.tupleEnt[n] == owner {
			return n, true
		}
	}
	return 0, false
}

// memberField resolves a source member name against owner. Numeric names map
// to tuple fields only on tuple records, with checked decimal parsing.
func (r *Result) memberField(owner EntityID, name string) memberFieldMatch {
	if !memberNameIsNumeric(name) {
		var fld EntityID
		if owner != 0 {
			fld = r.findField(owner, name)
		}
		return memberFieldMatch{kind: memberFieldNamed, field: fld, name: name}
	}
	if !syntax.IsTupleIndexText(name) {
		return memberFieldMatch{kind: memberFieldBadNumeric, name: name}
	}
	arity, ok := r.tupleArity(owner)
	if !ok {
		return memberFieldMatch{kind: memberFieldNumericNotTuple, name: name}
	}
	idx, ok := boundedTupleIndex(name, arity)
	if !ok {
		return memberFieldMatch{kind: memberFieldTupleOutOfRange, name: name, arity: arity}
	}
	return memberFieldMatch{kind: memberFieldTupleIndex, field: r.findField(owner, tupleFieldName(idx)), name: name, arity: arity}
}

// boundedTupleIndex parses a decimal tuple index without widening it into a
// host int unless it is smaller than the tuple's arity.
func boundedTupleIndex(text string, arity int) (int, bool) {
	v := 0
	for i := 0; i < len(text); i++ {
		v = v*10 + int(text[i]-'0')
		if v >= arity {
			return 0, false
		}
	}
	return v, true
}

// reportNumericMember emits the diagnostic for a numeric member that did not
// resolve to a tuple field; lexer-reported malformed indices stay quiet.
func (c *checker) reportNumericMember(n syntax.NodeID, recv TypeID, match memberFieldMatch) bool {
	switch match.kind {
	case memberFieldBadNumeric:
		return true
	case memberFieldTupleOutOfRange:
		c.errAt(n, cTupleIndexOutOfRange, match.name, c.foreignTypeArg(recv), match.arity, plural(match.arity))
		return true
	case memberFieldNumericNotTuple:
		help := "numeric member syntax is only for tuples; name the field explicitly"
		if owner := c.r.namedEnt(recv); owner != 0 {
			if c.r.findField(owner, "_"+match.name) != 0 {
				help = "write `._" + match.name + "` for field `_" + match.name + "`"
			}
		}
		c.errAtHelp(n, help, cNumericFieldNotTuple, c.foreignTypeArg(recv), match.name)
		return true
	}
	return false
}
