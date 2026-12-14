package vm

import "kigumi/internal/compiler/sem"

func (m *Machine) registerSha256() {
	m.host["crypto/sha256.hwSupported"] = func(*Machine, sem.EntityID, []*obj) *obj { return mkBool(false) }
	unreachable := func(m *Machine, _ sem.EntityID, _ []*obj) *obj {
		m.abort("sha256: the instruction path is native-only")
		return unitObj
	}
	m.host["crypto/sha256.hwBlocks"] = unreachable
}
