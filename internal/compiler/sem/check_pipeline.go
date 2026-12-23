package sem

import (
	"cmp"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// check runs the declaration phases over std alone, then over the user
// packages, then the whole-program phases once over both.
func check(mod *Module) *Result {
	r := buildStdUnit(mod)
	if r.Cancelled() {
		return r
	}
	return checkUser(r, mod)
}

func runPhases(r *Result, phases []func()) bool {
	for _, phase := range phases {
		if r.Cancelled() {
			return false
		}
		phase()
	}
	return true
}

// declPhases declare everything a body needs, for the packages added since the last pass.
func (r *Result) declPhases() []func() {
	return []func(){
		r.prepareProgram,
		r.collect,
		r.resolveImports,
		r.declareTypes,
		r.settleWrittenArgs,
		r.declareSignatures,
		r.checkTypeNomono,
		r.declareConsts,
		r.declareStatics,
		r.checkCSymbols,
		r.declareContextKeys,
		r.checkConstStaticVisibility,
		r.checkContextProviders,
		r.checkImpls,
		r.checkMetadataArguments,
		r.closeFieldParamForwarding,
	}
}

func (r *Result) bodyPhases() []func() {
	return []func(){r.planLazyBodies, r.checkBodies}
}

// postPhases look at the whole program and run once per check.
func (r *Result) postPhases() []func() {
	return []func(){
		r.markForwardedFieldCalls,
		r.bindLateFieldCalls,
		r.resolveRefCells,
		r.checkTaskContainerInsts,
		r.reportHiddenTasks,
		r.checkLeaseReturns,
		r.checkLeaseCaptures,
		r.checkAccelKeys,
		r.resolvePendingWitnessCallbacks,
		// Must precede checkEffects: late field edges add the concrete callee a
		// field or local eventually holds, and operation summaries read them.
		r.closeMethodFieldWrites,
		r.closeLateFieldEdges,
		// Must precede checkEffects: it appends hidden provider captures to
		// ClosureInfo.Captures, which computeDrop/computeDropOp read.
		r.checkContextRequirements,
		r.checkThreadBounds,
		r.checkErrorSend,
		r.checkEffects,
		r.checkInterruptHandlers,
		r.checkAsyncDirectBlocking,
		r.checkThreadPool,
		r.resolveExitItems,
		r.pruneEntryBinds,
		r.retractPoisonedBindings,
		r.checkRootBridges,
		r.checkForeignWake,
		r.checkNomono,
		r.reportUnused,
		r.reportUnusedLets,
		r.reportEqHash,
		r.reportLangItemsMissing,
		r.emit,
		r.indexPackageEntities,
	}
}

// Cancelled reports that the check stopped early, so the Result is partial.
func (r *Result) Cancelled() bool {
	if !r.cancelled && r.mod.Cancel != nil && r.mod.Cancel() {
		r.cancelled = true
	}
	return r.cancelled
}

func newResult(mod *Module, pkgs []*Package) *Result {
	if mod.Sources == nil {
		mod.Sources = &token.SourceStore{}
	}
	types := newTypeTable(cmp.Or(mod.PtrBits, 64))
	types.align64 = cmp.Or(mod.Align64, 8)
	r := &Result{
		sources:         mod.Sources,
		mod:             mod,
		Types:           types,
		Entities:        []Entity{{}},
		Scopes:          []Scope{{}},
		Overloads:       []OverloadSet{{}},
		Places:          []Place{{}},
		Instances:       map[EntityID][]Instance{},
		target:          mod.Target,
		noDefault:       mod.NoDefaultAllocator,
		recoverableOnly: mod.RecoverableOnly,
		noPlatform:      mod.NoPlatform,
		console:         mod.Console,
		blockingProfile: mod.BlockingProfile,
		denyPkgs:        denySet(mod.Deny),
		layerCeiling:    LayerShortName[mod.LayerCeiling],
		hasCeiling:      mod.LayerCeiling != "",
		artifactName:    mod.ArtifactName,
		parseFailed:     mod.ParseFailed,
		arch:            cmp.Or(mod.Arch, "amd64"),
		pathIndex:       map[string]PackageID{},
		fileIndex:       map[*syntax.Tree]FileID{},
		testFiles:       mod.TestFiles,
		placeIndex:      map[string]PlaceID{},
		seen:            map[diagKey]struct{}{},
		langItems:       map[string]EntityID{},

		selfWholeAssign:      map[EntityID]bool{},
		langItemMissing:      map[string]bool{},
		implicitMain:         map[PackageID]EntityID{},
		declScopes:           map[EntityID]ScopeID{},
		aliasState:           map[EntityID]uint8{},
		aliasParams:          map[EntityID][]EntityID{},
		primEntity:           map[TypeID]EntityID{},
		variantNames:         map[PackageID]map[string][]EntityID{},
		conformMemo:          map[conformKey]conformResult{},
		witnessSeen:          map[witnessPair]bool{},
		localWitness:         map[EntityID][]EntityID{},
		ifaceResult:          map[EntityID][]EntityID{},
		ifaceRecvFn:          map[literalEntKey]EntityID{},
		knownFn:              map[EntityID][]EntityID{},
		knownFieldFn:         map[fieldFnKey][]EntityID{},
		fieldParamEnts:       map[fieldFnKey]EntityID{},
		fieldWitnessOf:       map[fieldFnKey]EntityID{},
		fieldWitnessPoisoned: map[fieldFnKey]bool{},
		dropMemo:             map[TypeID]EffectSummary{},
		opDropMemo:           map[TypeID]OpSummary{},
		identPaths:           map[*syntax.Tree]map[syntax.NodeID]syntax.NodeID{},
		provides:             map[EntityID][]ProvideBinding{},
	}
	r.Files = []FileInfo{{}}
	r.Packages = []PackageInfo{{Path: "", Module: ""}}
	r.universe = r.newScope(ScopeUniverse, 0, 0, 0)
	r.prelude = r.newScope(ScopePrelude, r.universe, 0, 0)
	r.declareUniverse()
	r.addPackages(pkgs)
	return r
}
