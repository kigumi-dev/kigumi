package sem

import (
	"hash/maphash"
	"reflect"
	"sort"
	"unsafe"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// fieldClass says what a check does with a Result field of a shared std unit.
type fieldClass uint8

const (
	// fieldCopied is deep-copied: the check may write it.
	fieldCopied fieldClass = iota + 1
	// fieldFresh starts zero in every check: per-check state the unit never fills.
	fieldFresh
)

// resultFieldClass lists every Result field; TestResultFieldsClassified fails when one is missing.
var resultFieldClass = map[string]fieldClass{
	"Types":                   fieldCopied,
	"Entities":                fieldCopied,
	"Scopes":                  fieldCopied,
	"Files":                   fieldCopied,
	"Packages":                fieldCopied,
	"Bodies":                  fieldCopied,
	"Overloads":               fieldCopied,
	"Places":                  fieldCopied,
	"Instances":               fieldCopied,
	"TypeDecls":               fieldCopied,
	"Fns":                     fieldCopied,
	"Ifaces":                  fieldCopied,
	"Consts":                  fieldCopied,
	"Statics":                 fieldCopied,
	"Locals":                  fieldCopied,
	"Closures":                fieldCopied,
	"Fields":                  fieldCopied,
	"Variants":                fieldCopied,
	"TypeParams":              fieldCopied,
	"Comptime":                fieldCopied,
	"parseFailed":             fieldCopied,
	"sealed":                  fieldFresh,
	"snapshot":                fieldFresh,
	"replay":                  fieldFresh,
	"target":                  fieldCopied,
	"noDefault":               fieldCopied,
	"recoverableOnly":         fieldCopied,
	"noPlatform":              fieldCopied,
	"console":                 fieldCopied,
	"blockingProfile":         fieldCopied,
	"denyPkgs":                fieldCopied,
	"layerCeiling":            fieldCopied,
	"hasCeiling":              fieldCopied,
	"artifactName":            fieldCopied,
	"failedImports":           fieldCopied,
	"arch":                    fieldCopied,
	"universe":                fieldCopied,
	"prelude":                 fieldCopied,
	"pathIndex":               fieldCopied,
	"fileIndex":               fieldCopied,
	"placeIndex":              fieldCopied,
	"seen":                    fieldCopied,
	"derives":                 fieldCopied,
	"generated":               fieldCopied,
	"genFailed":               fieldCopied,
	"mod":                     fieldFresh,
	"sources":                 fieldFresh,
	"langItems":               fieldCopied,
	"stdKeyMemo":              fieldCopied,
	"ctorMemo":                fieldCopied,
	"langItemMissing":         fieldCopied,
	"langItemSites":           fieldCopied,
	"dropMemo":                fieldCopied,
	"opDropMemo":              fieldCopied,
	"opSites":                 fieldFresh,
	"fatalFamily":             fieldCopied,
	"thread":                  fieldCopied,
	"pkgEntity":               fieldCopied,
	"pkgEntityIndex":          fieldCopied,
	"pkgEntityCount":          fieldCopied,
	"fileScopes":              fieldCopied,
	"testFiles":               fieldCopied,
	"implicitMain":            fieldCopied,
	"importEdges":             fieldCopied,
	"stdImportGraph":          fieldCopied,
	"pendingImports":          fieldCopied,
	"order":                   fieldCopied,
	"bodiesChecked":           fieldCopied,
	"lo":                      fieldCopied,
	"lazyStdBodies":           fieldCopied,
	"bodyState":               fieldCopied,
	"demandBodies":            fieldCopied,
	"letBindings":             fieldCopied,
	"unresolvedNames":         fieldCopied,
	"resolveMisses":           fieldCopied,
	"cancelled":               fieldFresh,
	"declScopes":              fieldCopied,
	"aliasState":              fieldCopied,
	"aliasParams":             fieldCopied,
	"constComptime":           fieldCopied,
	"byValueMemo":             fieldCopied,
	"byValueDirty":            fieldCopied,
	"byValueDepth":            fieldCopied,
	"finiteSizeSteps":         fieldCopied,
	"primEntity":              fieldCopied,
	"variantNames":            fieldCopied,
	"conformMemo":             fieldCopied,
	"localWitness":            fieldCopied,
	"ifaceResult":             fieldCopied,
	"ifaceRecvFn":             fieldCopied,
	"knownFn":                 fieldCopied,
	"knownFieldFn":            fieldCopied,
	"fieldParamEnts":          fieldCopied,
	"fieldWitnessOf":          fieldCopied,
	"fieldWitnessPoisoned":    fieldCopied,
	"methodFieldCalls":        fieldCopied,
	"fieldBindOwners":         fieldCopied,
	"fieldPoisonForwards":     fieldCopied,
	"lateFieldEdges":          fieldCopied,
	"lateBindSites":           fieldCopied,
	"retractedBinds":          fieldCopied,
	"fnLocalField":            fieldCopied,
	"fnLocalFieldRead":        fieldCopied,
	"refAlias":                fieldCopied,
	"fnCopyAlias":             fieldCopied,
	"fieldPoisonSite":         fieldCopied,
	"literalFieldEnts":        fieldCopied,
	"fnUnions":                fieldCopied,
	"fnFieldUnions":           fieldCopied,
	"flow":                    fieldCopied,
	"fieldFnSites":            fieldCopied,
	"edgeFnSites":             fieldCopied,
	"fieldsByEnt":             fieldCopied,
	"fieldKeyByEnt":           fieldCopied,
	"nestedCalled":            fieldCopied,
	"fnResults":               fieldCopied,
	"fnResultWrites":          fieldCopied,
	"resultEnts":              fieldCopied,
	"containerEnts":           fieldCopied,
	"containerLits":           fieldCopied,
	"containerFields":         fieldCopied,
	"fnResultEnts":            fieldCopied,
	"identPaths":              fieldCopied,
	"pendingWitnessCallbacks": fieldCopied,
	"lifetimeEscapeSeen":      fieldCopied,
	"borrowArgs":              fieldCopied,
	"holders":                 fieldCopied,
	"taskEscapeSeen":          fieldCopied,
	"taskFutureUse":           fieldCopied,
	"taskHidden":              fieldCopied,
	"taskImplementers":        fieldCopied,
	"taskConvSorted":          fieldCopied,
	"taskConversions":         fieldCopied,
	"taskInsts":               fieldCopied,
	"taskContainerNeeds":      fieldCopied,
	"leaseReturns":            fieldCopied,
	"leaseCaptures":           fieldCopied,
	"leaseCalls":              fieldCopied,
	"leaseForward":            fieldCopied,
	"leaseWitnessForward":     fieldCopied,
	"leaseAlias":              fieldCopied,
	"taskHolds":               fieldCopied,
	"taskHoldings":            fieldCopied,
	"driverHolds":             fieldCopied,
	"futureHolds":             fieldCopied,
	"provides":                fieldCopied,
	"ctxValueRefs":            fieldCopied,
	"ctxImplicit":             fieldCopied,
	"stdDeferred":             fieldCopied,
	"ctxDeferred":             fieldCopied,
	"selfWholeAssign":         fieldCopied,
	"refCellRecvs":            fieldCopied,
	"refCellSeeds":            fieldCopied,
	"refCellEdges":            fieldCopied,
	"refCellSites":            fieldCopied,
	"refCellArgs":             fieldCopied,
	"asyncValues":             fieldCopied,
	"refCellValues":           fieldCopied,
	"refCellParams":           fieldCopied,
	"refCellHard":             fieldCopied,
	"refCellEdgeList":         fieldCopied,
	"refBackings":             fieldCopied,
	"refCellBacked":           fieldCopied,
	"refCellOwners":           fieldCopied,
	"selfLentArgs":            fieldCopied,
	"selfRecvCalls":           fieldCopied,
	"witnessPairs":            fieldCopied,
	"witnessSeen":             fieldCopied,
	"seal":                    fieldCopied,
	"refUses":                 fieldCopied,
	"instances":               fieldCopied,
	"instanceKeys":            fieldCopied,
	"closureOrigins":          fieldCopied,
	"ordinalMu":               fieldFresh,
	"openFixedMemo":           fieldFresh,
	"varNames":                fieldCopied,
	"closureOrdinals":         fieldCopied,
	"lifetimeStandIns":        fieldCopied,
	"closureSubsts":           fieldCopied,
	"envUse":                  fieldCopied,
	"localLifetimes":          fieldCopied,
	"localLifetimeFn":         fieldCopied,
	"retRefs":                 fieldCopied,
	"deferredClaims":          fieldCopied,
	"boxedParams":             fieldCopied,
	"boxedForwards":           fieldCopied,
	"lendSites":               fieldCopied,
	"insertedBorrows":         fieldCopied,
	"boxedLends":              fieldCopied,
	"recoverable":             fieldCopied,
	"pendingLends":            fieldCopied,
	"allocBlocks":             fieldCopied,
	"skipBody":                fieldCopied,
	"lazyPkg":                 fieldCopied,
}

func classOf(name string) fieldClass {
	if c, ok := resultFieldClass[name]; ok {
		return c
	}
	return fieldCopied
}

var (
	treeType  = reflect.TypeOf((*syntax.Tree)(nil))
	fileType  = reflect.TypeOf((*token.File)(nil))
	storeType = reflect.TypeOf((*token.SourceStore)(nil))
)

type ptrKey struct {
	p unsafe.Pointer
	t reflect.Type
}

type copier struct {
	ptrs  map[ptrKey]reflect.Value
	flat  map[reflect.Type]bool
	plans map[reflect.Type]structPlan
	// funcs counts the function values copied by reference; a std unit must hold none that reach back into itself.
	funcs int
}

func newCopier() *copier {
	return &copier{ptrs: map[ptrKey]reflect.Value{}, flat: map[reflect.Type]bool{}, plans: map[reflect.Type]structPlan{}}
}

func copyResult(src *Result) *Result {
	c := newCopier()
	dst := new(Result)
	sv, dv := reflect.ValueOf(src).Elem(), reflect.ValueOf(dst).Elem()
	c.ptrs[ptrKey{unsafe.Pointer(src), reflect.TypeOf(src)}] = reflect.ValueOf(dst)
	dv.Set(sv)
	t := dv.Type()
	for i := 0; i < t.NumField(); i++ {
		f := rewrap(dv.Field(i))
		if classOf(t.Field(i).Name) == fieldFresh {
			f.SetZero()
			continue
		}
		c.deep(f)
	}
	return dst
}

// rewrap drops the read-only flag of an unexported field so it can be read and set.
func rewrap(v reflect.Value) reflect.Value {
	return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
}

func (c *copier) isFlat(t reflect.Type) bool {
	if v, ok := c.flat[t]; ok {
		return v
	}
	var flat bool
	switch t.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Uintptr, reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128, reflect.String:
		flat = true
	case reflect.Array:
		flat = c.isFlat(t.Elem())
	case reflect.Struct:
		flat = true
		for i := 0; i < t.NumField(); i++ {
			if !c.isFlat(t.Field(i).Type) {
				flat = false
				break
			}
		}
	}
	c.flat[t] = flat
	return flat
}

// structPlan lists the fields of a struct type that reach memory a shallow copy shares.
type structPlan []planField

type planField struct {
	typ    reflect.Type
	offset uintptr
}

// sharedAfterUnit lists, per struct type, the fields no check writes once the std unit is built: copies point at the unit's own value.
// A check that writes one anyway changes the unit, which the verify mode of the unit checksum reports.
var sharedAfterUnit = map[reflect.Type]map[string]bool{
	reflect.TypeOf(FileInfo{}): setOf("Tree", "Types", "Uses", "Defs", "Scopes", "Coerce", "Calls", "Pats", "Matches", "Places", "Narrow", "Literals", "Asm",
		"OptChains", "ResultChains", "ResultTries", "ChainHoles", "CtxProviders", "Defaults", "Imported", "FieldMoves", "ItemInst", "Opens"),
	reflect.TypeOf(FnInfo{}): setOf("Metadata", "TypeParams", "Params", "RecvParams", "ConstParams", "Witnesses", "CtxDirect", "CtxDirectRefs"),
}

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

func (c *copier) plan(t reflect.Type) structPlan {
	if p, ok := c.plans[t]; ok {
		return p
	}
	var p structPlan
	for i := 0; i < t.NumField(); i++ {
		if f := t.Field(i); !c.isFlat(f.Type) && !sharedAfterUnit[t][f.Name] {
			p = append(p, planField{f.Type, f.Offset})
		}
	}
	c.plans[t] = p
	return p
}

// deep replaces everything v reaches through pointers, slices, maps and interfaces with a copy; v already holds a shallow copy of its value.
func (c *copier) deep(v reflect.Value) {
	if c.isFlat(v.Type()) {
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		base := unsafe.Pointer(v.UnsafeAddr())
		for _, f := range c.plan(v.Type()) {
			c.deep(reflect.NewAt(f.typ, unsafe.Add(base, f.offset)).Elem())
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			c.deep(v.Index(i))
		}
	case reflect.Pointer:
		if v.IsNil() || v.Type() == treeType || v.Type() == fileType || v.Type() == storeType {
			return
		}
		key := ptrKey{v.UnsafePointer(), v.Type()}
		if np, ok := c.ptrs[key]; ok {
			v.Set(np)
			return
		}
		np := reflect.New(v.Type().Elem())
		c.ptrs[key] = np
		np.Elem().Set(v.Elem())
		v.Set(np)
		c.deep(np.Elem())
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		n := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(n, v)
		v.Set(n)
		if !c.isFlat(v.Type().Elem()) {
			for i := 0; i < n.Len(); i++ {
				c.deep(n.Index(i))
			}
		}
	case reflect.Map:
		if v.IsNil() {
			return
		}
		n := reflect.MakeMapWithSize(v.Type(), v.Len())
		kt, et := v.Type().Key(), v.Type().Elem()
		keyFlat, elemFlat := c.isFlat(kt), c.isFlat(et)
		it := v.MapRange()
		for it.Next() {
			if keyFlat && elemFlat {
				n.SetMapIndex(it.Key(), it.Value())
				continue
			}
			k, e := reflect.New(kt).Elem(), reflect.New(et).Elem()
			k.Set(it.Key())
			e.Set(it.Value())
			c.deep(k)
			c.deep(e)
			n.SetMapIndex(k, e)
		}
		v.Set(n)
	case reflect.Interface:
		if v.IsNil() {
			return
		}
		e := reflect.New(v.Elem().Type()).Elem()
		e.Set(v.Elem())
		c.deep(e)
		v.Set(e)
	case reflect.Func:
		if !v.IsNil() {
			c.funcs++
		}
	}
}

var checksumSeed = maphash.MakeSeed()

// checksum hashes everything a Result reaches except the shared trees and files, which are hashed by size; map order does not matter.
func checksum(r *Result) uint64 {
	var h maphash.Hash
	h.SetSeed(checksumSeed)
	c := newCopier()
	c.hash(&h, rewrap(reflect.ValueOf(r).Elem()), map[ptrKey]bool{})
	return h.Sum64()
}

func (c *copier) hash(h *maphash.Hash, v reflect.Value, onPath map[ptrKey]bool) {
	switch v.Kind() {
	case reflect.Bool:
		maphash.WriteComparable(h, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		maphash.WriteComparable(h, v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		maphash.WriteComparable(h, v.Uint())
	case reflect.Float32, reflect.Float64:
		maphash.WriteComparable(h, v.Float())
	case reflect.String:
		h.WriteString(v.String())
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			c.hash(h, rewrap(v.Field(i)), onPath)
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			c.hash(h, v.Index(i), onPath)
		}
	case reflect.Slice:
		maphash.WriteComparable(h, v.Len())
		if v.IsNil() {
			return
		}
		for i := 0; i < v.Len(); i++ {
			c.hash(h, v.Index(i), onPath)
		}
	case reflect.Pointer:
		if v.IsNil() {
			h.WriteByte(0)
			return
		}
		if v.Type() == treeType {
			maphash.WriteComparable(h, (*syntax.Tree)(v.UnsafePointer()).Digest())
			return
		}
		if v.Type() == fileType {
			f := (*token.File)(v.UnsafePointer())
			h.WriteString(f.Name)
			h.Write(f.Src)
			maphash.WriteComparable(h, f.ID)
			return
		}
		if v.Type() == storeType {
			return
		}
		key := ptrKey{v.UnsafePointer(), v.Type()}
		if onPath[key] {
			h.WriteByte(1)
			return
		}
		onPath[key] = true
		c.hash(h, v.Elem(), onPath)
		delete(onPath, key)
	case reflect.Interface:
		if v.IsNil() {
			h.WriteByte(0)
			return
		}
		e := reflect.New(v.Elem().Type()).Elem()
		e.Set(v.Elem())
		h.WriteString(e.Type().String())
		c.hash(h, e, onPath)
	case reflect.Func, reflect.Chan:
		maphash.WriteComparable(h, v.IsNil())
	case reflect.Map:
		maphash.WriteComparable(h, v.Len())
		var sums []uint64
		it := v.MapRange()
		for it.Next() {
			var eh maphash.Hash
			eh.SetSeed(checksumSeed)
			k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			k.Set(it.Key())
			e.Set(it.Value())
			c.hash(&eh, k, onPath)
			c.hash(&eh, e, onPath)
			sums = append(sums, eh.Sum64())
		}
		sort.Slice(sums, func(i, j int) bool { return sums[i] < sums[j] })
		for _, s := range sums {
			maphash.WriteComparable(h, s)
		}
	}
}
