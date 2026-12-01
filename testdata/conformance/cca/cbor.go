package main

import "encoding/binary"

// head is a CBOR initial byte and argument in the shortest form.
func head(major byte, arg uint64) []byte {
	switch {
	case arg < 24:
		return []byte{major<<5 | byte(arg)}
	case arg <= 0xff:
		return []byte{major<<5 | 24, byte(arg)}
	case arg <= 0xffff:
		return binary.BigEndian.AppendUint16([]byte{major<<5 | 25}, uint16(arg))
	case arg <= 0xffffffff:
		return binary.BigEndian.AppendUint32([]byte{major<<5 | 26}, uint32(arg))
	}
	return binary.BigEndian.AppendUint64([]byte{major<<5 | 27}, arg)
}

func uint64v(v uint64) []byte { return head(0, v) }

func intv(v int64) []byte {
	if v < 0 {
		return head(1, uint64(-1-v))
	}
	return head(0, uint64(v))
}

func bstr(b []byte) []byte { return append(head(2, uint64(len(b))), b...) }

func tstr(s string) []byte { return append(head(3, uint64(len(s))), s...) }

func array(items ...[]byte) []byte {
	out := head(4, uint64(len(items)))
	for _, item := range items {
		out = append(out, item...)
	}
	return out
}

type kv [2][]byte

func pair(k, v []byte) kv { return kv{k, v} }

func mapOf(pairs ...kv) []byte {
	out := head(5, uint64(len(pairs)))
	for _, p := range pairs {
		out = append(out, p[0]...)
		out = append(out, p[1]...)
	}
	return out
}

func tag(n uint64, item []byte) []byte { return append(head(6, n), item...) }
