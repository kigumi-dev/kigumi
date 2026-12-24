package sem

// callbackOpSummaries lists only the wrapper's own facts; the callback's facts merge in at each call site.
var callbackOpSummaries = map[string]OpSummary{
	"alloc.Shared.with":          ownFacts(FactAlloc, FactPanic),
	"alloc.Shared.withMut":       ownFacts(FactAlloc, FactPanic),
	"alloc.Local.with":           ownFacts(FactAlloc, FactPanic),
	"alloc.Local.withMut":        ownFacts(FactAlloc, FactPanic),
	"array.Array.with":           ownFacts(FactAlloc),
	"array.Array.withMut":        ownFacts(FactAlloc),
	"prelude.FixedArray.withMut": ownFacts(),
	"array.Array.tryMap":         ownFacts(FactAlloc),
	"array.Array.tryFilter":      ownFacts(FactAlloc),
	"array.Array.trySortBy":      ownFacts(FactAlloc),
	"array.Array.trySort":        ownFacts(FactAlloc),
	"array.trySortedBy":          ownFacts(FactAlloc),
	"array.Array.trySorted":      ownFacts(FactAlloc),
	"ffi.Pin.with":               ownFacts(FactAlloc, FactPanic),
	"ffi.Pin.withMut":            ownFacts(FactAlloc, FactPanic),
	"ffi.HandleTable.with":       ownFacts(FactAlloc, FactPanic),
	"ffi.withAddress":            ownFacts(FactAlloc),
	"ffi.withAddressConst":       ownFacts(FactAlloc),
	"prelude.String.withUtf8":    ownFacts(FactAlloc),

	"sync.Mutex.withLock":            ownFacts(FactAlloc, FactPanic, FactSync, FactBlock),
	"sync.Mutex.withLockIfAvailable": ownFacts(FactAlloc, FactPanic, FactSync),
}

func ownFacts(facts ...OpFact) OpSummary {
	s := OpSummary{Known: true}
	for _, f := range facts {
		s.Facts[f] = OpFactState{Maybe: true}
	}
	return s
}

// HandSummaryFacts lists the non-allocation fact words of the hand-kept summaries, so the registry rows can be checked against them.
func HandSummaryFacts() map[string][]string {
	out := map[string][]string{}
	for _, tab := range []map[string]OpSummary{callbackOpSummaries, trustedOpSummaries} {
		for key, s := range tab {
			words := []string{}
			for f := OpFact(0); f < numOpFacts; f++ {
				if s.Facts[f].Maybe && f != FactAlloc {
					words = append(words, map[OpFact]string{FactRelease: "release", FactBlock: "block", FactSuspend: "suspend", FactPanic: "panic", FactIO: "io", FactSync: "sync", FactSpawn: "spawn"}[f])
				}
			}
			out[key] = words
		}
	}
	return out
}
