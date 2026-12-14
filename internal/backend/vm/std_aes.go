package vm

import "kigumi/internal/compiler/sem"

// The bodies of these are native-only, so the host entry wins even with NoAccel.
var standIns = map[string]bool{
	"crypto/sha256.hwSupported": true,
	"crypto/sha256.hwBlocks":    true,
	"crypto/aes.hwSupported":    true,
	"crypto/aes.hwEcb":          true,
	"crypto/aes.hwXts":          true,
	"crypto/aes.hwCtr":          true,
}

func (m *Machine) registerAes() {
	m.host["crypto/aes.hwSupported"] = func(*Machine, sem.EntityID, []*obj) *obj { return mkBool(false) }
	unreachable := func(m *Machine, _ sem.EntityID, _ []*obj) *obj {
		m.abort("aes: the instruction path is native-only")
		return unitObj
	}
	for _, key := range []string{"hwEcb", "hwXts", "hwCtr"} {
		m.host["crypto/aes."+key] = unreachable
	}
}
