package sem

import (
	"sync"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

type PackageInfo struct {
	Path      string
	Module    string
	Parent    PackageID
	Scope     ScopeID
	SCC       int
	Entry     FileID
	HasScript bool
	Std       bool
	Files     []FileID
	tests     map[string]EntityID
	// ImportPrefixes is Package.ImportPrefixes copied for import resolution.
	ImportPrefixes map[string]string
	Unavailable    func(name string) string
	AllocNone      bool
	Header         bool
}

// Result is the checked module. The checker builds it; Snapshot seals it into
// the immutable AnalysisSnapshot. The exported tables are the builder's
// working state: a caller treats them as read-only once the result is
// published, and builder appends after Snapshot panic.
type Result struct {
	Types      *TypeTable
	Entities   []Entity
	Scopes     []Scope
	Files      []FileInfo
	Packages   []PackageInfo
	Bodies     []BodyRef
	Overloads  []OverloadSet
	Places     []Place
	Instances  map[EntityID][]Instance
	TypeDecls  []TypeDeclInfo
	Fns        []FnInfo
	Ifaces     []InterfaceInfo
	Consts     []ConstInfo
	Statics    []StaticInfo
	Locals     []LocalInfo
	Closures   []ClosureInfo
	Fields     []FieldInfo
	Variants   []VariantInfo
	TypeParams []TypeParamInfo
	// Comptime lists the blocks the driver must evaluate before lowering.
	Comptime []ComptimeSite

	parseFailed bool
	// sealed marks a published result; AppendDiag refuses after this point.
	sealed          bool
	snapshot        *AnalysisSnapshot
	replay          *replayedCheck
	target          Target
	noDefault       bool
	recoverableOnly bool
	noPlatform      bool
	console         bool
	blockingProfile string
	denyPkgs        map[string]bool
	layerCeiling    Layer
	hasCeiling      bool
	artifactName    string
	failedImports   map[FileID]map[string]bool
	arch            string
	universe        ScopeID
	prelude         ScopeID
	pathIndex       map[string]PackageID
	fileIndex       map[*syntax.Tree]FileID
	placeIndex      map[string]PlaceID
	seen            map[diagKey]struct{}
	derives         []deriveRequest
	generated       []generatedFile
	// genFailed marks a DeriveGenerator failure (E1430, E1432), so CheckWith skips its rerun instead of burying the cause.
	genFailed bool
	mod       *Module
	sources   *token.SourceStore
	langItems map[string]EntityID
	// stdKeyMemo caches entityByStdKey answers for this check, including misses.
	stdKeyMemo map[string]EntityID
	// ctorMemo caches a column type's constructors, which every match arm asks for.
	ctorMemo map[TypeID]*ctorEntry

	langItemMissing map[string]bool
	langItemSites   map[string]langItemSite
	dropMemo        map[TypeID]EffectSummary
	opDropMemo      map[TypeID]OpSummary
	opSites         map[opSiteKey]map[EntityID]TypeID
	fatalFamily     map[string]bool
	thread          threadState
	pkgEntity       []EntityID
	pkgEntityIndex  [][]EntityID
	pkgEntityCount  int
	fileScopes      []ScopeID
	// testFiles indexes the syntax trees of loaded `_test.kg` files.
	testFiles      map[*syntax.Tree]bool
	implicitMain   map[PackageID]EntityID
	importEdges    [][]PackageID
	stdImportGraph map[PackageID][]PackageID
	pendingImports []pendingImport
	order          []PackageID
	bodiesChecked  bool
	// lo marks where the user pass starts; phases 1-18 scan from it, so the std pass is the same code with zero marks.
	lo stageMarks
	// lazyStdBodies defers the std bodies to the user pass, whose tokens decide which ones a lazy check needs.
	lazyStdBodies   bool
	bodyState       map[EntityID]bool
	demandBodies    bool
	letBindings     []EntityID
	unresolvedNames map[unresolvedKey]bool
	resolveMisses   int
	cancelled       bool
	declScopes      map[EntityID]ScopeID
	aliasState      map[EntityID]uint8
	aliasParams     map[EntityID][]EntityID
	// constComptime caches HasConstComptime for the plan's specialization check.
	constComptime map[EntityID]bool
	// byValueMemo caches containsByValue answers for the current top-level checkFiniteSize walk; the type table is
	// a DAG, so walking it per path is exponential in its depth.
	byValueMemo     map[byValueKey]bool
	byValueDirty    int
	byValueDepth    int
	finiteSizeSteps int
	primEntity      map[TypeID]EntityID
	variantNames    map[PackageID]map[string][]EntityID
	conformMemo     map[conformKey]conformResult
	// localWitness is an immutable local's witnesses when its let
	// initializer coerces it to an interface; check_root_bridge.go reads it.
	localWitness map[EntityID][]EntityID
	// ifaceResult is the witnesses a fn's interface result can come from; absent when a return is untracked.
	ifaceResult map[EntityID][]EntityID
	// ifaceRecvFn is the fn whose call result is an interface call's receiver.
	ifaceRecvFn map[literalEntKey]EntityID
	// knownFn is a local/param's known fn item target(s) traced through
	// `let` aliasing; check_root_bridge.go uses it for a captured-variable call.
	knownFn map[EntityID][]EntityID
	// knownFieldFn is a record field's known fn item target(s), keyed by
	// the local its literal was bound to; check_root_bridge.go uses it for a stored field.
	knownFieldFn map[fieldFnKey][]EntityID
	// fieldParamEnts caches the synthetic EntFieldParam minted for one
	// (parameter, field) pair; see EntFieldParam.
	fieldParamEnts map[fieldFnKey]EntityID
	// fieldWitnessOf is a never-reassignable field's source local/param (owner
	// not `mut`), aliased directly so per-call-site narrowing still sees through it.
	fieldWitnessOf map[fieldFnKey]EntityID
	// fieldWitnessPoisoned sticks once a field write isn't statically known, so
	// a later known write can't resurrect it; read indirectly via absence.
	fieldWitnessPoisoned map[fieldFnKey]bool
	// fieldsByEnt lists the fields of every key ever put in the four maps above, so writtenFields need not scan them.
	fieldsByEnt map[EntityID][]EntityID
	// methodFieldCalls stage a `mut self` method call site for
	// closeMethodFieldWrites, run once every body is checked.
	methodFieldCalls []methodFieldCallSite
	// fieldBindOwners is a field-param entity's EdgeFieldBind/EdgeIfaceArg
	// owners, so poisonFieldKeyGlobal can retract a now-stale edge.
	fieldBindOwners     map[EntityID][]EntityID
	fieldPoisonForwards []fieldPoisonForward
	lateFieldEdges      []lateFieldEdge
	lateBindSites       []lateBindSite
	retractedBinds      map[bindSite]bool
	fnLocalField        map[EntityID]fieldFnKey
	fnLocalFieldRead    map[EntityID]syntax.NodeID
	refAlias            map[EntityID]EntityID
	fnCopyAlias         map[EntityID]EntityID
	// fieldPoisonSite is best-effort: not every unresolved write is tracked.
	fieldPoisonSite map[fieldFnKey]fieldPoisonSiteInfo
	// literalFieldEnts caches literalFieldEnt's synthetic entity per literal node.
	literalFieldEnts        map[literalEntKey]EntityID
	fnUnions                []fnUnion
	fnFieldUnions           []fnFieldUnion
	flow                    flowState
	fieldFnSites            map[fieldSiteKey]fieldPoisonSiteInfo
	edgeFnSites             map[edgeSiteKey]fieldPoisonSiteInfo
	fieldKeyByEnt           map[EntityID]fieldFnKey
	nestedCalled            map[EntityID][]nestedFieldKey
	fnResults               map[EntityID]*fnResult
	fnResultWrites          []fnResultWrite
	resultEnts              map[literalEntKey]EntityID
	containerEnts           map[literalEntKey]EntityID
	containerLits           map[EntityID]bool
	containerFields         [4]EntityID
	fnResultEnts            map[EntityID]EntityID
	identPaths              map[*syntax.Tree]map[syntax.NodeID]syntax.NodeID
	pendingWitnessCallbacks []pendingWitnessCallback
	// lifetimeEscapeSeen dedupes an escaping (carrier, arg) pair.
	lifetimeEscapeSeen  map[lifetimeEscapeKey]bool
	borrowArgs          borrowArgState
	holders             holderState
	taskEscapeSeen      map[taskEscapeKey]bool
	taskFutureUse       map[taskEscapeKey]uint8
	taskHidden          []hiddenTaskSite
	taskImplementers    map[TypeID][]taskImpl
	taskConvSorted      int
	taskConversions     []taskConversion
	taskInsts           map[EntityID][]taskInst
	taskContainerNeeds  map[EntityID]map[EntityID]string
	leaseReturns        []leaseReturn
	leaseCaptures       []leaseCapture
	leaseCalls          []leaseCall
	leaseForward        map[EntityID]map[EntityID]map[EntityID]bool
	leaseWitnessForward map[EntityID]map[EntityID]map[EntityID]bool
	leaseAlias          map[EntityID]EntityID
	taskHolds           map[TypeID]bool
	taskHoldings        map[TypeID]taskHolding
	driverHolds         map[TypeID]bool
	futureHolds         map[futureKey]bool
	// provides maps a provider type's EntType entity to the context keys its
	// fields supply, declared by `@provides(...)`.
	provides map[EntityID][]ProvideBinding
	// ctxValueRefs are fn-value refs pending a post-fixpoint CtxReal check.
	ctxValueRefs []ctxValueRef
	// ctxImplicit: closures that capture a provider local only through a call's hidden argument.
	ctxImplicit map[EntityID][]EntityID
	// ctxDeferred: exclusive-access judgements on a provider, run once ctxImplicit is complete.
	ctxDeferred []func()
	// stdDeferred are exclusive-access judgements of std bodies that wait only for every std body; checkBodies settles them.
	stdDeferred     []func()
	selfWholeAssign map[EntityID]bool
	// refCell* decide `&mut` cell lowering (resolve_ref_cells.go); the fixpoint runs once every body is checked.
	refCellRecvs              []refCellRecv
	refCellSeeds              []EntityID
	refCellEdges              []refCellEdge
	refCellSites, refCellArgs []refCellSite
	asyncValues               []asyncValueSite
	refCellValues             []refCellValue
	refCellParams             map[EntityID]bool
	refCellHard               map[EntityID]bool
	refCellEdgeList           []refCellEdge
	refBackings               map[EntityID]EntityID
	refCellBacked             map[EntityID]bool
	refCellOwners             map[EntityID]bool
	selfLentArgs              []selfLentArg
	selfRecvCalls             []selfRecvCall
	witnessPairs              []witnessPair
	witnessSeen               map[witnessPair]bool
	seal                      witnessSeal
	refUses                   []RefScopeUse
	instances                 map[EntityID]InstanceInfo
	instanceKeys              map[string]EntityID
	closureOrigins            map[EntityID]EntityID
	ordinalMu                 sync.Mutex
	openFixedMemo             sync.Map
	varNames                  []string
	closureOrdinals           map[EntityID]int
	lifetimeStandIns          []EntityID
	closureSubsts             map[EntityID]map[EntityID]TypeID
	envUse                    envUses
	localLifetimes            map[localLifetimeKey]EntityID
	localLifetimeFn           EntityID
	retRefs                   *wrappedRetRefs
	deferredClaims            bool
	boxedParams               map[EntityID]bool
	boxedForwards             []boxedForward
	lendSites                 map[lendSite]lendSite
	insertedBorrows           map[lendSite]lentCall
	boxedLends                map[lendSite]bool
	recoverable               recoverableProfile
	pendingLends              []lendSite
	allocBlocks               []allocBlock
	skipBody, lazyPkg         []bool
}
