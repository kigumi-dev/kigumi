package sem

import "kigumi/internal/compiler/syntax"

// OpHop is one step of ExplainOpFact's first-cause chain.
type OpHop struct {
	File FileID
	Node syntax.NodeID
	Text string
}

// OpExplain is ExplainOpFact's answer: Maybe mirrors OpSummary.Facts[f], and
// Chain is empty exactly when Maybe is false.
type OpExplain struct {
	Maybe bool
	Chain []OpHop
}

// ExplainOpFact walks id's first cause for fact f, one hop per call/drop
// edge, stopping once an entity recurs back onto its own path.
func (r *Result) ExplainOpFact(id EntityID, f OpFact) OpExplain {
	s := r.opSummary(id)
	st := s.Facts[f]
	if !st.Maybe {
		return OpExplain{}
	}
	return OpExplain{Maybe: true, Chain: r.opHops(st.Cause, f, map[EntityID]bool{id: true})}
}

func (r *Result) opHops(cause OpCause, f OpFact, visited map[EntityID]bool) []OpHop {
	e := cause.Edge
	if cause.Unknown {
		return []OpHop{{e.File, e.Node, r.unknownText(e, f)}}
	}
	switch e.Kind {
	case EdgeAlloc, EdgePanic, EdgeIO, EdgeSuspend:
		if e.Kind == EdgeAlloc && copyWhy(e.Why) {
			return []OpHop{{e.File, e.Node, r.copyHop(e)}}
		}
		if e.Kind == EdgeAlloc && e.Why == whyDynamicResult {
			return []OpHop{{e.File, e.Node, dynamicResultText}}
		}
		return []OpHop{{e.File, e.Node, "may " + f.String() + " here"}}
	case EdgeDrop:
		return []OpHop{{e.File, e.Node, "drops `" + r.TypeString(e.Type) + "`, which may " + f.String()}}
	case EdgeCall, EdgeWitness, EdgeCallback:
		if e.Target == 0 || visited[e.Target] {
			return []OpHop{{e.File, e.Node, "calls a target whose own cause recurses back onto this path"}}
		}
		if lit, ok := r.arrayLiteralAt(e.File, e.Node); ok {
			return []OpHop{{e.File, e.Node, "builds `" + lit + "`, which may " + f.String()}}
		}
		head := OpHop{e.File, e.Node, "calls `" + r.Entities[e.Target].Name + "`"}
		visited[e.Target] = true
		callee := r.opSummary(e.Target)
		sub := callee.Facts[f]
		if !sub.Maybe {
			return []OpHop{head}
		}
		return append([]OpHop{head}, r.opHops(sub.Cause, f, visited)...)
	}
	return nil
}

// unknownText says why a fact is unknown, naming the callee or callback whose summary is not verified.
func (r *Result) unknownText(e EffectEdge, f OpFact) string {
	what := "reaches an unverified or dynamic operation (" + f.String() + ")"
	switch {
	case e.Kind == EdgeDrop:
		return what + ": the drop of `" + r.TypeString(e.Type) + "` is only known at run time"
	case e.Target != 0 && r.Entities[e.Target].Kind != EntClosure:
		return what + ": `" + r.Entities[e.Target].Name + "` has no body or reviewed summary"
	case e.Kind == EdgeCallback:
		return what + ": the function value passed here is not known"
	}
	return what
}

// OpConditions says in words what id's summary still waits on a caller to settle.
func (r *Result) OpConditions(id EntityID) []string {
	var out []string
	for _, d := range r.opSummary(id).Deps {
		name := r.depName(d)
		switch d.Kind {
		case DepParam:
			out = append(out, "calls parameter `"+name+"`")
		case DepField:
			out = append(out, "calls the function field `"+name+"`")
		case DepWitness:
			out = append(out, "calls requirement `"+name+"` through the caller's witness")
		case DepDrop:
			out = append(out, "drops a value of type parameter `"+name+"`")
		}
	}
	return out
}

// dynamicResultText says what a call through a function value allocates for, whichever function it holds.
const dynamicResultText = "calls a function value, whose result comes back boxed, so this allocates whichever function it holds"
