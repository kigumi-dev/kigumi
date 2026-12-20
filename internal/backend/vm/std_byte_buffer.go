package vm

import (
	"encoding/binary"
	"unicode/utf8"
)

// byteBuffer implements prelude.ByteBuffer, a Bytes object written in place; tryNew is Bytes.tryZeros. Nil for other keys.
func (m *Machine) byteBuffer(key string, a []*obj) *obj {
	switch key {
	case "prelude.ByteBuffer.set":
		buf, at := m.deref(a[0]), m.deref(a[1]).i
		if at < 0 || at >= int64(len(buf.str())) {
			m.abort("ByteBuffer.set: index out of range")
		}
		buf.str()[at] = byte(m.deref(a[2]).i)
		return unitObj
	case "prelude.ByteBuffer.getU64":
		buf, at := m.deref(a[0]), m.deref(a[1]).i
		if at < 0 || at > int64(len(buf.str())/8)-1 {
			m.abort("ByteBuffer.getU64: index out of range")
		}
		return mkInt(int64(binary.LittleEndian.Uint64(buf.str()[at*8:])), 64)
	case "prelude.ByteBuffer.setU64":
		buf, at := m.deref(a[0]), m.deref(a[1]).i
		if at < 0 || at > int64(len(buf.str())/8)-1 {
			m.abort("ByteBuffer.setU64: index out of range")
		}
		binary.LittleEndian.PutUint64(buf.str()[at*8:], uint64(m.deref(a[2]).i))
		return unitObj
	case "prelude.ByteBuffer.copyFrom", "prelude.ByteBuffer.copyFromString":
		buf, at, src := m.deref(a[0]), m.deref(a[1]).i, m.deref(a[2]).str()
		lo, hi := m.deref(a[3]).i, m.deref(a[4]).i
		if lo < 0 || lo > hi || hi > int64(len(src)) || at < 0 || at > int64(len(buf.str()))-(hi-lo) {
			m.abort("ByteBuffer.copyFrom: range out of bounds")
		}
		copy(buf.str()[at:], src[lo:hi])
		return unitObj
	case "prelude.ByteBuffer.freeze":
		return retain(m.deref(a[0]))
	case "prelude.ByteBuffer.freezeString":
		buf := m.deref(a[0])
		if !utf8.Valid(buf.str()) {
			m.abort("ByteBuffer.freezeString: invalid UTF-8")
		}
		buf.k = kStr
		return retain(buf)
	}
	return nil
}
