package sem

// StdUnitStats counts the checks that found a cached std unit and the units built for the cache.
// It exists for tests of callers (the driver, the editor) that check they share a unit.
func StdUnitStats() (hits, builds int64) { return unitCache.hits.Load(), unitCache.builds.Load() }
