package object

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"testing"
)

func TestStripELFDebugRelocatableRemapsReferences(t *testing.T) {
	strtab, off := testStringTable("global_fn", "local_data", "debug_sym", "undef_sym")
	symtab := bytes.Join([][]byte{
		testELFSym(0, 0, 0, 0, 0),
		testELFSym(off["global_fn"], 1, 2, 0, 1),
		testELFSym(off["local_data"], 0, 1, 0, 5),
		testELFSym(off["debug_sym"], 0, 1, 0, 2),
		testELFSym(off["undef_sym"], 1, 0, 0, 0),
	}, nil)
	rela := make([]byte, 24)
	binary.LittleEndian.PutUint64(rela[8:16], 1<<32|1) // symbol 1
	img := buildTestELF(1, []testELFSection{
		{name: ".text", typ: 1, flags: shfAlloc, data: []byte{0x90, 0x90, 0x90, 0x90}},
		{name: ".debug_info", typ: 1, data: []byte("debug data")},
		{name: ".rela.debug_info", typ: shtRela, data: rela, link: 7, info: 2, align: 8, entsize: 24},
		{name: ".rel.debug_info", typ: shtRel, data: rela, link: 7, info: 2, align: 8, entsize: 16},
		{name: ".data", typ: 1, data: []byte("DATA"), align: 8},
		{name: ".rela.data", typ: shtRela, data: rela, link: 7, info: 5, align: 8, entsize: 24},
		{name: ".symtab", typ: shtSymtab, data: symtab, link: 8, info: 1, align: 8, entsize: 24},
		{name: ".strtab", typ: 3, data: strtab, align: 1},
	})
	out, err := stripELFDebugImage(img)
	if err != nil {
		t.Fatal(err)
	}
	l, err := parseELFLayout(out)
	if err != nil {
		t.Fatalf("stripped image does not parse: %v", err)
	}
	secs, err := l.sections(out)
	if err != nil {
		t.Fatalf("stripped sections do not parse: %v", err)
	}
	byName := map[string]elfSection{}
	for _, s := range secs {
		if s.name == ".debug_info" || s.name == ".rela.debug_info" || s.name == ".rel.debug_info" {
			t.Errorf("%s survived", s.name)
		}
		byName[s.name] = s
	}
	if _, ok := byName[".data"]; !ok {
		t.Fatal(".data was removed")
	}
	if got, want := int(byName[".symtab"].link), indexOfName(secs, ".strtab"); got != want {
		t.Errorf(".symtab sh_link = %d, want %d", got, want)
	}
	relaData := byName[".rela.data"]
	if got, want := int(relaData.link), indexOfName(secs, ".symtab"); got != want {
		t.Errorf(".rela.data sh_link = %d, want %d", got, want)
	}
	if got, want := int(relaData.info), indexOfName(secs, ".data"); got != want {
		t.Errorf(".rela.data sh_info = %d, want %d", got, want)
	}
	if got := byName[".text"].offset; got != 64 {
		t.Errorf(".text moved from its fixed offset: %d", got)
	}

	st := byName[".symtab"]
	symData := out[int(st.offset):int(st.offset+st.size)]
	wantShndx := []uint16{
		0,
		uint16(indexOfName(secs, ".text")),
		uint16(indexOfName(secs, ".data")),
		0,
		0,
	}
	if len(symData) != len(wantShndx)*24 {
		t.Fatalf("symtab size = %d, want %d", len(symData), len(wantShndx)*24)
	}
	for i, want := range wantShndx {
		got := binary.LittleEndian.Uint16(symData[i*24+6 : i*24+8])
		if got != want {
			t.Errorf("symbol %d st_shndx = %d, want %d", i, got, want)
		}
	}

	f, err := elf.NewFile(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("debug/elf rejects the stripped relocatable object: %v", err)
	}
	defer f.Close()
	if f.Type != elf.ET_REL {
		t.Errorf("ELF type = %v, want ET_REL", f.Type)
	}
}

func indexOfName(secs []elfSection, name string) int {
	for i, s := range secs {
		if s.name == name {
			return i
		}
	}
	return -1
}

func TestStripELFDebugRemapsAllocatedDynsym(t *testing.T) {
	dynstr, off := testStringTable("data_sym", "debug_sym")
	dynsym := bytes.Join([][]byte{
		testELFSym(0, 0, 0, 0, 0),
		testELFSym(off["data_sym"], 1, 1, 0, 5),
		testELFSym(off["debug_sym"], 0, 1, 0, 4),
	}, nil)
	img := buildTestELF(1, []testELFSection{
		{name: ".text", typ: 1, flags: shfAlloc, data: []byte{0x90, 0x90, 0x90, 0x90}},
		{name: ".dynsym", typ: shtDynsym, flags: shfAlloc, data: dynsym, link: 3, info: 1, align: 8, entsize: 24},
		{name: ".dynstr", typ: 3, data: dynstr, align: 1},
		{name: ".debug_info", typ: 1, data: []byte("debug")},
		{name: ".data", typ: 1, data: []byte("DATA"), align: 8},
	})
	out, err := stripELFDebugImage(img)
	if err != nil {
		t.Fatal(err)
	}
	l, err := parseELFLayout(out)
	if err != nil {
		t.Fatal(err)
	}
	secs, err := l.sections(out)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]elfSection{}
	for _, s := range secs {
		byName[s.name] = s
	}
	if _, ok := byName[".debug_info"]; ok {
		t.Fatal(".debug_info survived")
	}
	dynsymSec := byName[".dynsym"]
	if int(dynsymSec.link) != indexOfName(secs, ".dynstr") {
		t.Errorf(".dynsym sh_link = %d, want %d", dynsymSec.link, indexOfName(secs, ".dynstr"))
	}
	if dynsymSec.offset != 72 {
		t.Errorf(".dynsym moved from its fixed offset: %d", dynsymSec.offset)
	}
	symData := out[int(dynsymSec.offset):int(dynsymSec.offset+dynsymSec.size)]
	wantShndx := []uint16{0, uint16(indexOfName(secs, ".data")), 0}
	for i, want := range wantShndx {
		got := binary.LittleEndian.Uint16(symData[i*24+6 : i*24+8])
		if got != want {
			t.Errorf("symbol %d st_shndx = %d, want %d", i, got, want)
		}
	}
}

func TestStripELFDebugPreservesProgramHeaderRanges(t *testing.T) {
	img := buildTestELF(2, []testELFSection{
		{name: ".text", typ: 1, flags: shfAlloc, data: []byte{1, 2, 3, 4}},
		{name: ".debug_info", typ: 1, data: []byte("debug")},
	})
	base := len(img)
	const phent = 56
	phoff := base
	marker := []byte("segment-tail-bytes-survive-strip!")
	segOff := phoff + phent
	ph := make([]byte, phent)
	binary.LittleEndian.PutUint32(ph[0:4], 1) // PT_LOAD
	binary.LittleEndian.PutUint64(ph[8:16], uint64(segOff))
	binary.LittleEndian.PutUint64(ph[32:40], uint64(len(marker)))
	img = append(img, ph...)
	img = append(img, marker...)
	binary.LittleEndian.PutUint64(img[32:40], uint64(phoff))
	binary.LittleEndian.PutUint16(img[54:56], phent)
	binary.LittleEndian.PutUint16(img[56:58], 1)

	out, err := stripELFDebugImage(img)
	if err != nil {
		t.Fatal(err)
	}
	if got := out[segOff : segOff+len(marker)]; !bytes.Equal(got, marker) {
		t.Fatalf("program-header segment bytes were not preserved: %q", got)
	}
}

func TestStripELFDebugKeepsHeaderWithoutProgramHeaders(t *testing.T) {
	img := buildTestELF(2, []testELFSection{
		{name: ".bss", typ: shtNobits, flags: shfAlloc, size: 0x100},
		{name: ".debug_info", typ: 1, data: []byte("accessible debug info")},
	})
	// The fixture has no program headers and only NOBITS allocated sections,
	// which used to leave fixed at zero and drop the ELF header.
	out, err := stripELFDebugImage(img)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) < 64 || !bytes.HasPrefix(out, []byte("\x7fELF")) {
		t.Fatalf("stripped image dropped the ELF header: len=%d prefix=%q", len(out), out[:min(4, len(out))])
	}
	l, err := parseELFLayout(out)
	if err != nil {
		t.Fatalf("stripped image header is invalid: %v", err)
	}
	secs, err := l.sections(out)
	if err != nil {
		t.Fatalf("stripped sections are invalid: %v", err)
	}
	names := map[string]bool{}
	for _, s := range secs {
		names[s.name] = true
	}
	if !names[".bss"] || names[".debug_info"] {
		t.Errorf("sections after strip = %v", names)
	}
}

func TestStripELFDebugRejectsMalformedLayout(t *testing.T) {
	valid := buildTestELF(1, []testELFSection{
		{name: ".text", typ: 1, flags: shfAlloc, data: []byte{0x90}},
		{name: ".debug_info", typ: 1, data: []byte("debug")},
		{name: ".data", typ: 1, data: []byte("x"), align: 8},
	})
	shoff := binary.LittleEndian.Uint64(valid[40:48])
	shnum := binary.LittleEndian.Uint16(valid[60:62])
	sec1 := int(shoff) + 64
	mutate := func(f func(b []byte)) []byte {
		b := append([]byte{}, valid...)
		f(b)
		return b
	}
	cases := map[string][]byte{
		"truncated header":   valid[:40],
		"tiny section entry": mutate(func(b []byte) { binary.LittleEndian.PutUint16(b[58:60], 63) }),
		"shstr out of range": mutate(func(b []byte) { binary.LittleEndian.PutUint16(b[62:64], shnum) }),
		"shoff overflow":     mutate(func(b []byte) { binary.LittleEndian.PutUint64(b[40:48], ^uint64(0)) }),
		"shnum overflow": mutate(func(b []byte) {
			binary.LittleEndian.PutUint16(b[60:62], 0xffff)
			binary.LittleEndian.PutUint64(b[40:48], uint64(len(valid)))
		}),
		"phdr table out": mutate(func(b []byte) {
			binary.LittleEndian.PutUint16(b[54:56], 56)
			binary.LittleEndian.PutUint16(b[56:58], 1)
			binary.LittleEndian.PutUint64(b[32:40], uint64(len(valid)-8))
		}),
		"phdr entry too small": mutate(func(b []byte) {
			binary.LittleEndian.PutUint16(b[54:56], 16)
			binary.LittleEndian.PutUint16(b[56:58], 1)
			binary.LittleEndian.PutUint64(b[32:40], 64)
		}),
		"section data out": mutate(func(b []byte) { binary.LittleEndian.PutUint64(b[sec1+24:sec1+32], uint64(len(valid)+1)) }),
		"section size overflow": mutate(func(b []byte) {
			binary.LittleEndian.PutUint64(b[sec1+24:sec1+32], uint64(len(valid)))
			binary.LittleEndian.PutUint64(b[sec1+32:sec1+40], ^uint64(0))
		}),
		"section name out": mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[sec1:sec1+4], 0xffffffff) }),
	}
	for name, img := range cases {
		if _, err := stripELFDebugImage(img); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}

	// A huge alignment must be rejected instead of trying to allocate padding.
	huge := buildTestELF(1, []testELFSection{
		{name: ".text", typ: 1, flags: shfAlloc, data: []byte{0x90}},
		{name: ".debug_info", typ: 1, data: []byte("debug")},
		{name: ".data", typ: 1, data: []byte("x"), align: 1 << 40},
	})
	if _, err := stripELFDebugImage(huge); err == nil {
		t.Error("huge section alignment should be rejected")
	}
}
