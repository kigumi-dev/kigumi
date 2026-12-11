package vm

// eraseCompact zeros a compact Array[u8] in place, before deref would expand it.
func eraseCompact(key string, a []*obj) bool {
	if key != "mem.secureErase" && key != "mem.eraseFixed" || len(a) == 0 {
		return false
	}
	base := derefRaw(a[0])
	if base == nil || base.k != kFixed || !base.fixed().packed.Load() {
		return false
	}
	clear(base.fixed().raw)
	return true
}
