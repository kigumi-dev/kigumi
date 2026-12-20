package schema

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"reflect"
	"sort"
	"strconv"
)

// digest hashes v's JSON encoding; struct field order is fixed and map
// keys sort, so no extra canonicalization is needed. A value JSON cannot
// encode falls back to the same structural encoding with pointers followed
// and unsupported values named deterministically, never memory addresses.
func digest(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		var buf bytes.Buffer
		writeCanonicalValue(&buf, reflect.ValueOf(v), 0)
		data = buf.Bytes()
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeCanonicalValue(b *bytes.Buffer, v reflect.Value, depth int) {
	if depth > 256 || !v.IsValid() {
		b.WriteString("null")
		return
	}
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
		if v.IsNil() {
			b.WriteString("null")
			return
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Bool:
		b.WriteString(strconv.FormatBool(v.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		b.WriteString(strconv.FormatInt(v.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		b.WriteString(strconv.FormatUint(v.Uint(), 10))
	case reflect.Float32, reflect.Float64:
		bits := 64
		if v.Kind() == reflect.Float32 {
			bits = 32
		}
		f := v.Float()
		switch {
		case math.IsNaN(f):
			b.WriteString(`{"$float":"NaN"}`)
		case math.IsInf(f, 1):
			b.WriteString(`{"$float":"+Inf"}`)
		case math.IsInf(f, -1):
			b.WriteString(`{"$float":"-Inf"}`)
		default:
			b.WriteString(strconv.FormatFloat(f, 'g', -1, bits))
		}
	case reflect.String:
		data, _ := json.Marshal(v.String())
		b.Write(data)
	case reflect.Slice:
		if v.IsNil() {
			b.WriteString("null")
			return
		}
		writeCanonicalList(b, v, depth)
	case reflect.Array:
		writeCanonicalList(b, v, depth)
	case reflect.Map:
		if v.IsNil() {
			b.WriteString("null")
			return
		}
		type mapEntry struct {
			key string
			val reflect.Value
		}
		entries := make([]mapEntry, 0, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			var kb bytes.Buffer
			writeCanonicalValue(&kb, iter.Key(), depth+1)
			key, _ := json.Marshal(kb.String())
			entries = append(entries, mapEntry{string(key), iter.Value()})
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
		b.WriteByte('{')
		for i, e := range entries {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(e.key)
			b.WriteByte(':')
			writeCanonicalValue(b, e.val, depth+1)
		}
		b.WriteByte('}')
	case reflect.Struct:
		typ := v.Type()
		b.WriteByte('{')
		first := true
		for i := 0; i < v.NumField(); i++ {
			field := typ.Field(i)
			if field.PkgPath != "" {
				continue
			}
			if !first {
				b.WriteByte(',')
			}
			first = false
			name, _ := json.Marshal(field.Name)
			b.Write(name)
			b.WriteByte(':')
			writeCanonicalValue(b, v.Field(i), depth+1)
		}
		b.WriteByte('}')
	default:
		name, _ := json.Marshal(v.Type().String())
		b.WriteString(`{"$unsupported":`)
		b.Write(name)
		b.WriteByte('}')
	}
}

func writeCanonicalList(b *bytes.Buffer, v reflect.Value, depth int) {
	b.WriteByte('[')
	for i := 0; i < v.Len(); i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		writeCanonicalValue(b, v.Index(i), depth+1)
	}
	b.WriteByte(']')
}

// digestBytes hashes raw bytes (a generated file's text) the same way.
func digestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
