package object

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

type testELFSection struct {
	name    string
	typ     uint32
	flags   uint64
	data    []byte
	size    uint64 // used for SHT_NOBITS
	link    uint32
	info    uint32
	align   uint64
	entsize uint64
}

// buildTestELF makes a minimal little-endian ELF64 with a null section, the
// caller's sections (1-based indexes), and a .shstrtab section appended last.
func buildTestELF(fileType uint16, sections []testELFSection) []byte {
	all := make([]testELFSection, 0, len(sections)+2)
	all = append(all, testELFSection{typ: 0})
	all = append(all, sections...)
	shstrIndex := len(all)
	all = append(all, testELFSection{name: ".shstrtab", typ: 3, align: 1})

	names := []byte{0}
	nameOff := make([]uint32, len(all))
	for i := 1; i < len(all); i++ {
		nameOff[i] = uint32(len(names))
		names = append(names, all[i].name...)
		names = append(names, 0)
	}
	all[shstrIndex].data = names

	out := make([]byte, 64)
	offsets := make([]uint64, len(all))
	sizes := make([]uint64, len(all))
	for i := 1; i < len(all); i++ {
		s := &all[i]
		for len(out)%8 != 0 {
			out = append(out, 0)
		}
		offsets[i] = uint64(len(out))
		if s.typ == shtNobits {
			sizes[i] = s.size
			continue
		}
		sizes[i] = uint64(len(s.data))
		out = append(out, s.data...)
	}
	for len(out)%8 != 0 {
		out = append(out, 0)
	}
	shoff := len(out)
	for i := 0; i < len(all); i++ {
		s := &all[i]
		h := make([]byte, 64)
		binary.LittleEndian.PutUint32(h[0:4], nameOff[i])
		binary.LittleEndian.PutUint32(h[4:8], s.typ)
		binary.LittleEndian.PutUint64(h[8:16], s.flags)
		binary.LittleEndian.PutUint64(h[24:32], offsets[i])
		binary.LittleEndian.PutUint64(h[32:40], sizes[i])
		binary.LittleEndian.PutUint32(h[40:44], s.link)
		binary.LittleEndian.PutUint32(h[44:48], s.info)
		align := s.align
		if align == 0 {
			align = 1
		}
		binary.LittleEndian.PutUint64(h[48:56], align)
		binary.LittleEndian.PutUint64(h[56:64], s.entsize)
		out = append(out, h...)
	}

	copy(out[0:4], "\x7fELF")
	out[4] = 2 // ELFCLASS64
	out[5] = 1 // little endian
	out[6] = 1 // EV_CURRENT
	binary.LittleEndian.PutUint16(out[16:18], fileType)
	binary.LittleEndian.PutUint16(out[18:20], 62) // EM_X86_64
	binary.LittleEndian.PutUint32(out[20:24], 1)
	binary.LittleEndian.PutUint64(out[40:48], uint64(shoff))
	binary.LittleEndian.PutUint16(out[52:54], 64)
	binary.LittleEndian.PutUint16(out[58:60], 64)
	binary.LittleEndian.PutUint16(out[60:62], uint16(len(all)))
	binary.LittleEndian.PutUint16(out[62:64], uint16(shstrIndex))
	return out
}

func testELFSym(nameOff uint32, bind, typ, other byte, shndx uint16) []byte {
	b := make([]byte, 24)
	binary.LittleEndian.PutUint32(b[0:4], nameOff)
	b[4] = bind<<4 | typ
	b[5] = other
	binary.LittleEndian.PutUint16(b[6:8], shndx)
	return b
}

func testStringTable(names ...string) ([]byte, map[string]uint32) {
	b := []byte{0}
	off := map[string]uint32{}
	for _, n := range names {
		off[n] = uint32(len(b))
		b = append(b, n...)
		b = append(b, 0)
	}
	return b, off
}

func TestReadELFSymbolBindingsAndVisibility(t *testing.T) {
	strtab, off := testStringTable("global_fn", "local_fn", "weak_var", "undef_ext")
	symtab := bytes.Join([][]byte{
		testELFSym(0, 0, 0, 0, 0),
		testELFSym(off["global_fn"], 1, 2, 2, 1), // global function, hidden
		testELFSym(off["local_fn"], 0, 2, 0, 1),  // local function
		testELFSym(off["weak_var"], 2, 1, 3, 1),  // weak object, protected
		testELFSym(off["undef_ext"], 1, 0, 0, 0), // global undefined
	}, nil)
	img := buildTestELF(1, []testELFSection{
		{name: ".text", typ: 1, flags: shfAlloc, data: []byte{0x90}},
		{name: ".symtab", typ: shtSymtab, data: symtab, link: 3, info: 2, align: 8, entsize: 24},
		{name: ".strtab", typ: 3, data: strtab, align: 1},
	})
	path := filepath.Join(t.TempDir(), "a.o")
	if err := os.WriteFile(path, img, 0o644); err != nil {
		t.Fatal(err)
	}
	syms, err := ReadSymbols(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Symbol{
		"global_fn": {Name: "global_fn", Defined: true, Binding: BindingGlobal, Visibility: VisibilityHidden},
		"local_fn":  {Name: "local_fn", Defined: true, Binding: BindingLocal},
		"weak_var":  {Name: "weak_var", Defined: true, Binding: BindingWeak, Visibility: VisibilityProtected},
		"undef_ext": {Name: "undef_ext", Binding: BindingGlobal},
	}
	if len(syms) != len(want) {
		t.Fatalf("got %d symbols, want %d: %+v", len(syms), len(want), syms)
	}
	for _, s := range syms {
		ws, ok := want[s.Name]
		if !ok {
			t.Fatalf("unexpected symbol %+v", s)
		}
		if s != ws {
			t.Errorf("%s = %+v, want %+v", s.Name, s, ws)
		}
	}
	if !want["global_fn"].SatisfiesUndefined() || !want["weak_var"].SatisfiesUndefined() {
		t.Error("global/weak definitions must satisfy undefined references")
	}
	if want["local_fn"].SatisfiesUndefined() || want["undef_ext"].SatisfiesUndefined() {
		t.Error("local/undefined symbols must not satisfy undefined references")
	}
}

type testCOFFSection struct {
	name string // literal /N long names are kept as-is
	data []byte
}

type testCOFFSymbol struct {
	name    string
	section int16
	storage uint8
	value   uint32
}

func buildTestCOFF(sections []testCOFFSection, symbols []testCOFFSymbol, strings []string) []byte {
	nsec := len(sections)
	hdrSize := 20 + nsec*40
	out := make([]byte, hdrSize)
	for i, s := range sections {
		ptr := 0
		if len(s.data) > 0 {
			for len(out)%4 != 0 {
				out = append(out, 0)
			}
			ptr = len(out)
			out = append(out, s.data...)
		}
		h := 20 + i*40
		if len(s.name) >= 8 && s.name[0] != '/' {
			panic("test section name too long: " + s.name)
		}
		copy(out[h:h+8], s.name)
		if len(s.data) > 0 {
			binary.LittleEndian.PutUint32(out[h+16:h+20], uint32(len(s.data)))
			binary.LittleEndian.PutUint32(out[h+20:h+24], uint32(ptr))
		}
	}
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	symPtr := 0
	if symbols != nil || strings != nil {
		symPtr = len(out)
		for _, s := range symbols {
			rec := make([]byte, 18)
			copy(rec[0:8], s.name)
			binary.LittleEndian.PutUint32(rec[8:12], s.value)
			binary.LittleEndian.PutUint16(rec[12:14], uint16(s.section))
			rec[16] = s.storage
			out = append(out, rec...)
		}
		strSize := 4
		for _, s := range strings {
			strSize += len(s) + 1
		}
		out = append(out, make([]byte, 4)...)
		binary.LittleEndian.PutUint32(out[len(out)-4:], uint32(strSize))
		for _, s := range strings {
			out = append(out, s...)
			out = append(out, 0)
		}
	}
	binary.LittleEndian.PutUint16(out[0:2], 0x8664)
	binary.LittleEndian.PutUint16(out[2:4], uint16(nsec))
	binary.LittleEndian.PutUint32(out[8:12], uint32(symPtr))
	binary.LittleEndian.PutUint32(out[12:16], uint32(len(symbols)))
	return out
}

func TestReadCOFFSymbolBindings(t *testing.T) {
	img := buildTestCOFF(
		[]testCOFFSection{{name: ".text", data: []byte{0x90, 0x90}}},
		[]testCOFFSymbol{
			{name: "local_s", section: 1, storage: 3},
			{name: "global_e", section: 1, storage: 2},
			{name: "weak_ext", section: 1, storage: 105},
			{name: "undef_e", section: 0, storage: 2},
		},
		nil,
	)
	path := filepath.Join(t.TempDir(), "a.obj")
	if err := os.WriteFile(path, img, 0o644); err != nil {
		t.Fatal(err)
	}
	syms, err := ReadSymbols(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Symbol{
		"local_s":  {Name: "local_s", Defined: true, Binding: BindingLocal},
		"global_e": {Name: "global_e", Defined: true, Binding: BindingGlobal},
		"weak_ext": {Name: "weak_ext", Defined: true, Binding: BindingWeak},
		"undef_e":  {Name: "undef_e", Binding: BindingGlobal},
	}
	if len(syms) != len(want) {
		t.Fatalf("got %d symbols, want %d: %+v", len(syms), len(want), syms)
	}
	for _, s := range syms {
		if ws, ok := want[s.Name]; !ok || s != ws {
			t.Errorf("%s = %+v, want %+v", s.Name, s, ws)
		}
	}
}

func testWasmUvar(v uint64) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func buildTestWasmSymbols(records []byte, count uint64) []byte {
	symtab := append(testWasmUvar(count), records...)
	sub := append([]byte{8}, testWasmUvar(uint64(len(symtab)))...)
	sub = append(sub, symtab...)
	link := append(testWasmUvar(2), sub...)
	body := append(testWasmUvar(7), []byte("linking")...)
	body = append(body, link...)
	sec := append([]byte{0}, testWasmUvar(uint64(len(body)))...)
	sec = append(sec, body...)
	out := []byte{0, 'a', 's', 'm', 1, 0, 0, 0}
	return append(out, sec...)
}

func testWasmName(s string) []byte {
	b := append(testWasmUvar(uint64(len(s))), s...)
	return b
}

func TestReadWasmSymbolBindingsAndCommonData(t *testing.T) {
	var records []byte
	// Common data: flags 3 (binding common), name, size, alignment byte 0x80.
	records = append(records, 1)
	records = append(records, testWasmUvar(3)...)
	records = append(records, testWasmName("common_buf")...)
	records = append(records, testWasmUvar(128)...)
	records = append(records, 0x80)
	// Hidden global defined function.
	records = append(records, 0)
	records = append(records, testWasmUvar(0x4)...)
	records = append(records, testWasmUvar(0)...)
	records = append(records, testWasmName("hidden_fn")...)
	// Local defined data with segment/offset/size.
	records = append(records, 1)
	records = append(records, testWasmUvar(2)...)
	records = append(records, testWasmName("local_data")...)
	records = append(records, testWasmUvar(0)...)
	records = append(records, testWasmUvar(0)...)
	records = append(records, testWasmUvar(4)...)
	// Weak defined function.
	records = append(records, 0)
	records = append(records, testWasmUvar(1)...)
	records = append(records, testWasmUvar(1)...)
	records = append(records, testWasmName("weak_fn")...)

	img := buildTestWasmSymbols(records, 4)
	path := filepath.Join(t.TempDir(), "a.o")
	if err := os.WriteFile(path, img, 0o644); err != nil {
		t.Fatal(err)
	}
	syms, err := ReadSymbols(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Symbol{
		"common_buf": {Name: "common_buf", Defined: true, Binding: BindingCommon},
		"hidden_fn":  {Name: "hidden_fn", Defined: true, Binding: BindingGlobal, Visibility: VisibilityHidden},
		"local_data": {Name: "local_data", Defined: true, Binding: BindingLocal},
		"weak_fn":    {Name: "weak_fn", Defined: true, Binding: BindingWeak},
	}
	if len(syms) != len(want) {
		t.Fatalf("got %d symbols, want %d: %+v", len(syms), len(want), syms)
	}
	for _, s := range syms {
		if ws, ok := want[s.Name]; !ok || s != ws {
			t.Errorf("%s = %+v, want %+v", s.Name, s, ws)
		}
	}
}

func TestReadMalformedWasm(t *testing.T) {
	cases := map[string][]byte{
		"no linking":        []byte{0, 'a', 's', 'm', 1, 0, 0, 0},
		"truncated section": {0, 'a', 's', 'm', 1, 0, 0, 0, 0, 0x80, 0x80, 0x80},
	}
	// Common data record missing its alignment byte.
	badRecord := append([]byte{1}, testWasmUvar(3)...)
	badRecord = append(badRecord, testWasmName("x")...)
	badRecord = append(badRecord, testWasmUvar(16)...)
	cases["truncated common"] = buildTestWasmSymbols(badRecord, 1)
	// Section table claims one symbol but the record is absent.
	cases["missing record"] = buildTestWasmSymbols(nil, 1)
	for name, img := range cases {
		path := filepath.Join(t.TempDir(), "bad.o")
		if err := os.WriteFile(path, img, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadSymbols(path); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
