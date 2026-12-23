package sem

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// A std unit is the std packages checked alone; a check adds its user packages to a private copy.

type unitMode uint8

const (
	unitEnv    unitMode = iota // the process default decides
	unitFresh                  // build a unit for this check only
	unitShared                 // reuse the cached unit
	unitVerify                 // shared, and the unit must be unchanged afterwards
)

var (
	defaultUnitMode  atomic.Uint32
	defaultUnitCache atomic.Int32
)

// ConfigureStdUnit sets the process default: "off" builds a unit per check, "verify" also checks the cached one stays unchanged, else it is shared.
// cache is how many units to keep; 0 keeps 2.
func ConfigureStdUnit(mode string, cache int) {
	m := unitShared
	switch mode {
	case "off":
		m = unitFresh
	case "verify":
		m = unitVerify
	}
	defaultUnitMode.Store(uint32(m))
	defaultUnitCache.Store(int32(cache))
}

func (m *Module) unitMode() unitMode {
	if m.unit != unitEnv {
		return m.unit
	}
	if d := unitMode(defaultUnitMode.Load()); d != unitEnv {
		return d
	}
	return unitShared
}

type stdUnit struct {
	key   string
	res   *Result
	store *token.SourceStore
	// pkgs are the unit's own std packages in the order the Result numbers them.
	pkgs    []*Package
	sumOnce sync.Once
	sum     uint64
}

// unitEligible says the check may use a unit. Lazy std bodies need the user's tokens and a body-order hook the std bodies, so they stay two-pass.
// A caller's source store must hold the std files at its reserved IDs, so the IDs in a unit mean the same in every check.
func unitEligible(mod *Module, std []*Package) bool {
	if mod.LazyBodies != nil || mod.bodyOrder != nil {
		return false
	}
	return mod.Sources == nil || stdAtReservedIDs(mod.Sources, std)
}

func stdAtReservedIDs(s *token.SourceStore, std []*Package) bool {
	for _, p := range std {
		for _, t := range p.Files {
			if id := t.File.ID; id == 0 || int(id) > s.Reserved() || s.File(id) != t.File {
				return false
			}
		}
	}
	return true
}

func check(mod *Module) *Result {
	std, _ := splitPackages(mod.Packages)
	if !unitEligible(mod, std) {
		return checkTwoPass(mod)
	}
	var u *stdUnit
	private := mod.unitMode() == unitFresh
	if private {
		u = buildUnit(mod, std, "")
	} else {
		key := unitKey(mod, std)
		u = unitCache.get(key, func() *stdUnit { return buildUnit(mod, std, key) })
	}
	verify := mod.unitMode() == unitVerify && !private
	if verify {
		u.sumOnce.Do(func() { u.sum = checksum(u.res) })
	}
	r := u.attach(mod, std, private)
	out := checkUser(r, mod)
	if verify {
		if sum := checksum(u.res); sum != u.sum {
			panic(fmt.Sprintf("sem: the std unit changed during a check (checksum %x, was %x)", sum, u.sum))
		}
	}
	return out
}

// checkTwoPass checks without a unit. A sealed std tree (one a unit was built from) cannot take the checker's growth, so it is forked first.
func checkTwoPass(mod *Module) *Result {
	forked := mod
	var aliases map[*syntax.Tree]*syntax.Tree
	for i, p := range mod.Packages {
		if !p.Std || !slices.ContainsFunc(p.Files, (*syntax.Tree).Sealed) {
			continue
		}
		if forked == mod {
			cp := *mod
			cp.Packages = slices.Clone(mod.Packages)
			forked, aliases = &cp, map[*syntax.Tree]*syntax.Tree{}
		}
		np := *p
		np.Files = make([]*syntax.Tree, len(p.Files))
		for j, t := range p.Files {
			np.Files[j] = t.Fork()
			aliases[t] = np.Files[j]
			if t == p.Entry {
				np.Entry = np.Files[j]
			}
		}
		forked.Packages[i] = &np
	}
	r := buildStdUnit(forked)
	if !r.Cancelled() {
		r = checkUser(r, mod)
	}
	for orig, fork := range aliases {
		r.fileIndex[orig] = r.fileIndex[fork]
	}
	return r
}

// buildUnit checks forks of the std packages, so the caller's trees and files keep their own numbering.
func buildUnit(mod *Module, std []*Package, key string) *stdUnit {
	pkgs := forkPackages(std, mod.Sources == nil)
	sm := *mod
	sm.Packages = pkgs
	sm.Sources = &token.SourceStore{}
	if mod.Sources != nil {
		sm.Sources = mod.Sources.Prefix()
	}
	sm.Cancel = nil
	// Everything else the std pass could read from the module is in the key; these are per-caller and must not reach the unit.
	sm.TestFiles, sm.BuildProgram, sm.ParseFailed, sm.SessionCell, sm.Name, sm.deriveGen = nil, "", false, nil, "", nil
	r := newResult(&sm, pkgs)
	if runPhases(r, r.declPhases()) {
		runPhases(r, r.bodyPhases())
	}
	for i := 1; i < len(r.Files); i++ {
		r.Files[i].Tree.Seal()
	}
	for i := range r.Packages {
		r.Packages[i].Unavailable = nil
	}
	u := &stdUnit{key: key, res: r, store: sm.Sources, pkgs: pkgs}
	if len(r.ctxDeferred) != 0 {
		panic("sem: a std unit holds deferred closures")
	}
	return u
}

// forkPackages forks the std trees; renumber clears their IDs so the unit's own store numbers them.
func forkPackages(std []*Package, renumber bool) []*Package {
	out := make([]*Package, len(std))
	for i, p := range std {
		np := *p
		np.Files = make([]*syntax.Tree, len(p.Files))
		for j, t := range p.Files {
			np.Files[j] = t.Fork()
			if renumber {
				np.Files[j].File.ID = 0
			}
			if t == p.Entry {
				np.Entry = np.Files[j]
			}
		}
		out[i] = &np
	}
	return out
}

// attach gives the check a Result holding the unit's std state: a private copy of a shared unit, the unit itself when only this check uses it.
func (u *stdUnit) attach(mod *Module, std []*Package, private bool) *Result {
	r := u.res
	if !private {
		r = copyResult(u.res)
	}
	adopt := mod.Sources != nil
	switch {
	case mod.Sources != nil:
		r.sources = mod.Sources
	case private:
		r.sources, mod.Sources = u.store, u.store
	default:
		r.sources = u.store.Clone()
		mod.Sources = r.sources
	}
	u.aliasTrees(r, std, adopt)
	return r
}

// adopt makes the Result read the caller's own tree for a std file: the caller's tree takes on the nodes the unit grew, and the Result's tables
// keyed by tree move to it. A tree that cannot (it was grown some other way) stays on the unit's fork.
func (u *stdUnit) adopt(r *Result, f FileID, caller *syntax.Tree) {
	unit := r.Files[f].Tree
	if caller == unit || !caller.AdoptGrowth(unit) {
		return
	}
	r.Files[f].Tree = caller
	if m, ok := r.identPaths[unit]; ok {
		r.identPaths[caller] = m
		delete(r.identPaths, unit)
	}
}

// aliasTrees lets the caller's own std trees find their files in the Result.
func (u *stdUnit) aliasTrees(r *Result, std []*Package, adopt bool) {
	sorted := sortPackages(std)
	for i, p := range sorted {
		unitFiles := r.Packages[i+1].Files
		files := slices.Clone(p.Files)
		slices.SortStableFunc(files, func(a, b *syntax.Tree) int { return cmp.Compare(a.File.Name, b.File.Name) })
		for j, t := range files {
			if j >= len(unitFiles) {
				continue
			}
			r.fileIndex[t] = unitFiles[j]
			if adopt {
				u.adopt(r, unitFiles[j], t)
			}
		}
		r.Packages[i+1].Unavailable = p.Unavailable
	}
}

func unitKey(mod *Module, std []*Package) string {
	h := sha256.New()
	for _, p := range sortPackages(std) {
		fmt.Fprintf(h, "pkg %q %q %v %v %v\n", p.Path, p.Module, p.AllocNone, p.Header, p.ImportPrefixes)
		files := slices.Clone(p.Files)
		slices.SortStableFunc(files, func(a, b *syntax.Tree) int { return cmp.Compare(a.File.Name, b.File.Name) })
		for _, t := range files {
			id := unitSourceID(mod, t)
			fmt.Fprintf(h, "file %q %q %v %v %d %d\n", t.File.Name, t.File.DisplayName, t.File.Generated, t == p.Entry, id, len(t.File.Src))
			h.Write(t.File.Src)
		}
	}
	fmt.Fprintf(h, "%#v\n", unitOptions{mod.Target, mod.NestedModules, mod.OffTarget, mod.derived, mod.NoDefaultAllocator, mod.RecoverableOnly, mod.NoPlatform, mod.Console,
		mod.BlockingProfile, mod.PtrBits, mod.Align64, mod.Arch, mod.Deny, mod.LayerCeiling, mod.ArtifactName, mod.OS, mod.IsrContracts, mod.Interrupt, mod.DepInterrupt})
	return fmt.Sprintf("%x", h.Sum(nil))
}

// unitOptions are the module settings the std pass reads; a user pass reads the rest from its own module.
type unitOptions struct {
	Target             Target
	NestedModules      []string
	OffTarget          map[string]string
	Derived            bool
	NoDefaultAllocator bool
	RecoverableOnly    bool
	NoPlatform         bool
	Console            bool
	BlockingProfile    string
	PtrBits, Align64   int
	Arch               string
	Deny               []string
	LayerCeiling       string
	ArtifactName       string
	OS                 string
	IsrContracts       IsrContracts
	Interrupt          any
	DepInterrupt       []DepInterrupt
}

type unitEntry struct {
	key   string
	ready chan struct{}
	unit  *stdUnit
}

// unitsCache keeps the most recently used units; a check holding an evicted one keeps it alive.
type unitsCache struct {
	mu      sync.Mutex
	entries []*unitEntry
	hits    atomic.Int64
	builds  atomic.Int64
}

var unitCache unitsCache

func unitCacheSize() int {
	if n := int(defaultUnitCache.Load()); n > 0 {
		return n
	}
	return 2
}

// get returns the unit for key, building it once however many checks ask at the same time.
// A builder that panics leaves no entry behind: waiters retry and the panic reaches the one that built.
func (c *unitsCache) get(key string, build func() *stdUnit) *stdUnit {
	for {
		c.mu.Lock()
		var found *unitEntry
		for i, e := range c.entries {
			if e.key == key {
				copy(c.entries[1:i+1], c.entries[:i])
				c.entries[0] = e
				found = e
				break
			}
		}
		if found != nil {
			c.mu.Unlock()
			<-found.ready
			if found.unit != nil {
				c.hits.Add(1)
				return found.unit
			}
			continue
		}
		e := &unitEntry{key: key, ready: make(chan struct{})}
		kept := append([]*unitEntry{e}, c.entries...)
		if n := unitCacheSize(); len(kept) > n {
			kept = kept[:n:n]
		}
		c.entries = append([]*unitEntry(nil), kept...)
		c.mu.Unlock()
		c.builds.Add(1)
		return c.build(e, build)
	}
}

func (c *unitsCache) build(e *unitEntry, build func() *stdUnit) *stdUnit {
	done := false
	defer func() {
		if !done {
			c.mu.Lock()
			c.entries = slices.DeleteFunc(c.entries, func(x *unitEntry) bool { return x == e })
			c.mu.Unlock()
		}
		close(e.ready)
	}()
	e.unit = build()
	done = true
	return e.unit
}

// unitSourceID is the ID a std file holds in the caller's source store; 0 when the module has none, since the unit numbers them itself.
func unitSourceID(mod *Module, t *syntax.Tree) token.SourceID {
	if mod.Sources == nil {
		return 0
	}
	return t.File.ID
}

// StdUnitEnabled reports whether checks share a std unit by default; "off" turns the sharing, and the callers that arrange for it, off.
func StdUnitEnabled() bool { return unitMode(defaultUnitMode.Load()) != unitFresh }
