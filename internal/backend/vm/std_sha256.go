package vm

import "kigumi/internal/compiler/sem"

// The bodies of these are native-only, so the host entry wins even with NoAccel.
var standIns = map[string]bool{
	"crypto/sha256.hwSupported": true,
	"crypto/sha256.hwBlocks":    true,
}

func (m *Machine) registerSha256() {
	m.host["crypto/sha256.hwSupported"] = func(*Machine, sem.EntityID, []*obj) *obj { return mkBool(false) }
	unreachable := func(m *Machine, _ sem.EntityID, _ []*obj) *obj {
		m.abort("sha256: the instruction path is native-only")
		return unitObj
	}
	m.host["crypto/sha256.hwBlocks"] = unreachable
}
