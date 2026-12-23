package sem

import (
	"reflect"
	"runtime"
	"time"
	"unsafe"
)

// RootForwardFrames reruns the root-bridge reach and counts its calleeHopsWith frames.
func RootForwardFrames(r *Result) int {
	runner := r.rootRunner()
	if runner == 0 {
		return 0
	}
	return r.inferRootRun(r.effectNodes(), runner).forwardFrames
}

// SetBodyOrder makes the check visit bodies in the order reorder returns.
func (m *Module) SetBodyOrder(reorder func(*Result, []EntityID) []EntityID) { m.bodyOrder = reorder }

// IsStdEntity reports whether id is declared in a std package.
func (r *Result) IsStdEntity(id EntityID) bool { return r.Packages[r.Entities[id].Pkg].Std }

// VarKeyedMemos counts the memo entries whose key type holds an inference variable.
func (r *Result) VarKeyedMemos() map[string]int {
	out := map[string]int{}
	for k := range r.conformMemo {
		if r.Types.ContainsVar(k.t) {
			out["conformMemo"]++
		}
	}
	for t := range r.dropMemo {
		if r.Types.ContainsVar(t) {
			out["dropMemo"]++
		}
	}
	for t := range r.opDropMemo {
		if r.Types.ContainsVar(t) {
			out["opDropMemo"]++
		}
	}
	for t := range r.ctorMemo {
		if r.Types.ContainsVar(t) {
			out["ctorMemo"]++
		}
	}
	for t := range r.taskHolds {
		if r.Types.ContainsVar(t) {
			out["taskHolds"]++
		}
	}
	for t := range r.driverHolds {
		if r.Types.ContainsVar(t) {
			out["driverHolds"]++
		}
	}
	return out
}

// SetUnitMode picks how a check uses the std unit: "fresh", "shared" or "verify".
func (m *Module) SetUnitMode(mode string) {
	m.unit = map[string]unitMode{"fresh": unitFresh, "shared": unitShared, "verify": unitVerify}[mode]
}

// CopiedFuncs counts the function values a copy of r would share with it.
func (r *Result) CopiedFuncs() int {
	c := newCopier()
	dst := new(Result)
	sv, dv := reflect.ValueOf(r).Elem(), reflect.ValueOf(dst).Elem()
	c.ptrs[ptrKey{unsafe.Pointer(r), reflect.TypeOf(r)}] = reflect.ValueOf(dst)
	dv.Set(sv)
	for i := 0; i < dv.NumField(); i++ {
		if classOf(dv.Type().Field(i).Name) == fieldCopied {
			c.deep(rewrap(dv.Field(i)))
		}
	}
	return c.funcs
}

// UnitCosts times building a std unit, copying it, and checksumming it, for the cost report.
func UnitCosts(mod *Module) (build, copyTime, sum time.Duration, heapMB, copyMB float64) {
	std, _ := splitPackages(mod.Packages)
	var m1, m2 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m1)
	t0 := time.Now()
	u := buildUnit(mod, std, "")
	build = time.Since(t0)
	runtime.GC()
	runtime.ReadMemStats(&m2)
	heapMB = float64(m2.HeapAlloc-m1.HeapAlloc) / 1e6
	var m3, m4 runtime.MemStats
	runtime.ReadMemStats(&m3)
	t1 := time.Now()
	copyResult(u.res)
	copyTime = time.Since(t1)
	runtime.ReadMemStats(&m4)
	copyMB = float64(m4.TotalAlloc-m3.TotalAlloc) / 1e6
	t2 := time.Now()
	checksum(u.res)
	sum = time.Since(t2)
	return
}

// FieldCopyTimes times the deep copy of each Result field.
func FieldCopyTimes(r *Result) map[string]time.Duration {
	c := newCopier()
	dst := new(Result)
	sv, dv := reflect.ValueOf(r).Elem(), reflect.ValueOf(dst).Elem()
	c.ptrs[ptrKey{unsafe.Pointer(r), reflect.TypeOf(r)}] = reflect.ValueOf(dst)
	dv.Set(sv)
	out := map[string]time.Duration{}
	for i := 0; i < dv.NumField(); i++ {
		if classOf(dv.Type().Field(i).Name) == fieldCopied {
			t0 := time.Now()
			c.deep(rewrap(dv.Field(i)))
			out[dv.Type().Field(i).Name] = time.Since(t0)
		}
	}
	return out
}

// UnitCacheStats counts the checks that found a cached std unit and the units built for the cache.
func UnitCacheStats() (hits, builds int64) { return unitCache.hits.Load(), unitCache.builds.Load() }
