package sem

import (
	"slices"
	"strings"
)

// OpFact is one closed-vocabulary operation a summary answers for. An
// unrecognized fact on an older schema reads as unknown, never as false.
type OpFact uint8

const (
	FactAlloc OpFact = iota
	FactRelease
	FactBlock
	FactSuspend
	FactPanic
	FactIO
	FactSync
	FactSpawn
	numOpFacts
)

func (f OpFact) String() string {
	names := [numOpFacts]string{
		FactAlloc: "allocate", FactRelease: "release", FactBlock: "block",
		FactSuspend: "suspend", FactPanic: "panic", FactIO: "perform I/O",
		FactSync: "synchronize", FactSpawn: "spawn a task",
	}
	if int(f) >= len(names) {
		return "unknown operation"
	}
	return names[f]
}

// OpSummarySchemaVersion bumps when the artifact encoding changes shape; an
// unrecognized version reads back as fully unknown, not as "no operations".
const OpSummarySchemaVersion = 3

// Mobility says whether a Future's state may move between workers: all
// Send is migratable, anything else stays on its task's executor.
type Mobility uint8

const (
	MobilityUnknown Mobility = iota
	MobilityMigratable
	MobilityExecutorBound
)

func (m Mobility) String() string {
	switch m {
	case MobilityMigratable:
		return "migratable"
	case MobilityExecutorBound:
		return "executorBound"
	}
	return ""
}

// OpCause is the first-cause reason behind one fact's Maybe bit: a concrete
// edge, or Unknown for a dynamic target or an untrusted bodiless callee.
type OpCause struct {
	Edge    EffectEdge
	Unknown bool
}

// OpFactState is one fact's answer plus its provenance: InterruptUnsafe applies only to FactSync (whether that
// sync primitive is interrupt-safe), Offloaded only to FactBlock (blocks a bounded provider's worker, not this agent).
type OpFactState struct {
	Maybe           bool
	Cause           OpCause
	InterruptUnsafe bool
	Offloaded       bool
	// Contract is set when every cause of this fact is a reviewed sync/MMIO contract; a plain cause outranks it.
	Contract bool
}

// OpDepKind says what a pending dependency of a summary waits on.
type OpDepKind uint8

const (
	// DepParam is a call of a fn-typed parameter; the call site's argument settles it.
	DepParam OpDepKind = iota
	// DepField is a call of a fn-typed field of a parameter.
	DepField
	// DepWitness is a call through a `pure?` requirement; the caller's resolved witness settles it.
	DepWitness
	// DepDrop is the drop of a type parameter; the call's type argument settles it.
	DepDrop
)

// OpDep is one dependency a summary still waits on. Ent is the parameter (or type parameter) and
// Field or Req the field or requirement under it.
type OpDep struct {
	Kind  OpDepKind
	Ent   EntityID
	Field EntityID
	Req   EntityID
}

func (k OpDepKind) String() string {
	return [...]string{DepParam: "param", DepField: "field", DepWitness: "requirement", DepDrop: "drop"}[k]
}

// depName is the source name a dependency waits on, as the explain output and the artifact show it.
func (r *Result) depName(d OpDep) string {
	switch d.Kind {
	case DepField:
		return r.Entities[d.Ent].Name + "." + r.Entities[d.Field].Name
	case DepWitness:
		return r.Entities[d.Req].Name
	}
	return r.Entities[d.Ent].Name
}

func (a OpDep) compare(b OpDep) int {
	switch {
	case a.Kind != b.Kind:
		return int(a.Kind) - int(b.Kind)
	case a.Ent != b.Ent:
		return int(a.Ent) - int(b.Ent)
	case a.Field != b.Field:
		return int(a.Field) - int(b.Field)
	}
	return int(a.Req) - int(b.Req)
}

// OpSummary is a node's closed operation summary. Deps are the dependencies a caller's concrete
// argument still has to settle; a caller-less strict boundary reads a non-empty set as unsafe.
type OpSummary struct {
	Known bool
	// Deps is sorted and duplicate-free, so equal summaries have equal Deps.
	Deps  []OpDep
	Facts [numOpFacts]OpFactState
	// Untrusted marks a reach into a bodiless callee or an asm block with no reviewed contract behind it.
	Untrusted bool
	// Contracts is the sorted, `;`-joined set of reviewed sync/MMIO contract identities reached.
	Contracts string
}

// Unresolved reports whether the summary still waits on a caller's argument.
func (s OpSummary) Unresolved() bool { return len(s.Deps) > 0 }

func (s OpSummary) sameAs(o OpSummary) bool {
	return s.Known == o.Known && s.Facts == o.Facts && s.Untrusted == o.Untrusted && s.Contracts == o.Contracts && slices.Equal(s.Deps, o.Deps)
}

func insertDep(deps []OpDep, d OpDep) []OpDep {
	i, found := slices.BinarySearchFunc(deps, d, OpDep.compare)
	if found {
		return deps
	}
	return slices.Insert(slices.Clone(deps), i, d)
}

func unionDeps(a, b []OpDep) []OpDep {
	out := a
	for _, d := range b {
		out = insertDep(out, d)
	}
	return out
}

// opSummary is the public entry point: a fixed node resolves immediately,
// every other one reads the fixpoint inferOpSummaries already settled.
func (r *Result) opSummary(id EntityID) OpSummary {
	if s, ok := r.opFixedSummary(id); ok {
		return s
	}
	return *r.opSummaryPtr(id)
}

func (r *Result) opSummaryPtr(id EntityID) *OpSummary {
	if r.Entities[id].Kind == EntClosure {
		return &r.closure(id).Ops
	}
	return &r.Fn(id).Ops
}

// stdKey names a bodiless std function the way the runtime's dispatch tables key it (mir.StdKey's format);
// sem cannot import mir, so this is the one place both the alloc and blocking registries key against.
func (r *Result) stdKey(id EntityID) string {
	ent := &r.Entities[id]
	info := r.Fn(id)
	key := strings.TrimPrefix(r.Packages[ent.Pkg].Path, "std/")
	if info.Owner != 0 {
		key += "." + r.Entities[info.Owner].Name
	}
	return key + "." + ent.Name
}
