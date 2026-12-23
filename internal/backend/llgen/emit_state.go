package llgen

import (
	"strings"

	"kigumi/internal/compiler/mir"
	midir "kigumi/internal/compiler/mir/ir"
	mirreach "kigumi/internal/compiler/mir/reach"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/lang/target"
)

type emitter struct {
	p            *mir.Program
	entryAllocas []string
	cancelFlag   string
	hoisting     bool
	freestanding bool
	library      bool
	exportFrames bool
	// foreignDeclared is set once the module declares the runtime's thread-local frame state.
	foreignDeclared bool
	// threads mirrors the runtime's KIGUMI_THREADS, which makes its per-thread state really thread-local.
	threads      bool
	layout       target.Layout
	entrySymbol  string
	reachable    *mirreach.Reachability
	r            *sem.Result
	out          strings.Builder
	strs         map[string]string
	strList      []string
	descs        map[sem.EntityID]string
	vdescs       map[sem.EntityID]string
	primDescs    map[string]string
	ctorKeys     map[int64]string
	tables       strings.Builder
	foreign      map[string]string
	helpers      strings.Builder
	cio          map[string]bool
	ntypes       int
	tmp          int
	stdDrops     map[sem.EntityID]bool
	shim         *cshim
	modAsm       strings.Builder
	symPrefix    string
	scalar       map[midir.LocalID]scalarInfo
	raw          map[midir.LocalID]bool
	fnItems      map[string]fnItem
	stdBinds     []stdBind
	stdBindOf    map[string]string
	constVals    map[string]constVal
	constShape   map[string]constVal
	aggLabels    map[string]bool
	constIndex   map[string]int
	constOrder   []string
	constKey     map[midir.LocalID]string
	constOwned   map[midir.LocalID]bool
	aggs         map[sem.TypeID]*aggInfo
	aggOrder     []sem.TypeID
	aggDone      map[sem.TypeID]bool
	stbDone      map[sem.TypeID]bool
	protoDone    map[protoKey]bool
	direct       map[midir.LocalID]*aggInfo
	addr         map[midir.LocalID]bool
	boxTmp       map[midir.LocalID]bool
	crossSrc     map[midir.LocalID]midir.LocalID
	countedX     map[midir.LocalID]countedCross
	refDone      map[string]bool
	nameAlias    map[midir.LocalID]bool
	lentCells    map[midir.LocalID]bool
	sigs         map[*midir.Func]*aggSig
	sig          *aggSig
	inPlace      map[midir.LocalID]bool
	elide        map[midir.LocalID]midir.LocalID
	ssigs        map[*midir.Func]*scalarSig
	ssig         *scalarSig
	wrapNeed     map[wrapperKey]bool
	instDescs    map[sem.TypeID]instDesc
	descAdapters map[string]*descAdapter
	tn           tnTable
	wrapDone     map[wrapperKey]bool
	catch        bool
	abiSym       string
	unwind       *unwindFrame
	outer        *outerDrops
	at           siteAt
	std          stdUse
	intrinsics   map[string]string

	immortalStatics map[sem.EntityID]bool
	// boxes is nil during final emission; recording must not change the generated program.
	boxes *boxRecord
}
