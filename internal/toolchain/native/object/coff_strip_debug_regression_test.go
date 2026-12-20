package object

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestStripCOFFDebugResolvesLongSectionNames(t *testing.T) {
	img := buildTestCOFF(
		[]testCOFFSection{
			{name: ".text", data: []byte{1, 2, 3, 4}},
			{name: "/4", data: []byte{0xde, 0xad, 0xbe, 0xef}},
		},
		nil,                     // NumberOfSymbols stays 0
		[]string{".debug_info"}, // first long name lives at string-table offset 4
	)
	path := filepath.Join(t.TempDir(), "a.o")
	if err := os.WriteFile(path, img, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := StripCOFFDebug(path); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Error("long-named debug section data survived")
	}
	f, err := pe.NewFile(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("stripped COFF does not parse: %v", err)
	}
	if len(f.Sections) != 2 {
		t.Fatalf("got %d sections, want 2", len(f.Sections))
	}
	if f.Sections[0].Name != ".text" {
		t.Errorf("section 0 = %q, want .text", f.Sections[0].Name)
	}
	if f.Sections[1].Name != ".debug_info" {
		t.Errorf("section 1 = %q, want .debug_info", f.Sections[1].Name)
	}
	if f.Sections[1].Size != 0 {
		t.Errorf("debug section keeps %d raw bytes", f.Sections[1].Size)
	}
	if data, _ := f.Sections[0].Data(); !bytes.Equal(data, []byte{1, 2, 3, 4}) {
		t.Errorf(".text data changed: %v", data)
	}
	symPtr := int(binary.LittleEndian.Uint32(out[8:12]))
	if symPtr == 0 || symPtr+4 > len(out) {
		t.Fatalf("symbol table/string table pointer %d was dropped", symPtr)
	}
	strSize := binary.LittleEndian.Uint32(out[symPtr : symPtr+4])
	if strSize != 16 || !bytes.Contains(out[symPtr:symPtr+int(strSize)], []byte(".debug_info")) {
		t.Errorf("string table was not preserved: size=%d bytes=%q", strSize, out[symPtr:])
	}
}

func TestStripCOFFDebugRejectsMalformedObjects(t *testing.T) {
	valid := buildTestCOFF(
		[]testCOFFSection{
			{name: ".text", data: []byte{1, 2, 3, 4}},
			{name: "/4", data: []byte{0xde, 0xad, 0xbe, 0xef}},
		},
		[]testCOFFSymbol{{name: "sym", section: 1, storage: 2}},
		[]string{".debug_info"},
	)
	symPtr := binary.LittleEndian.Uint32(valid[8:12])
	symCount := binary.LittleEndian.Uint32(valid[12:16])
	strPos := int(symPtr) + int(symCount)*18
	sec0 := 20
	sec1 := 20 + 40
	mutate := func(f func(b []byte)) []byte {
		b := append([]byte{}, valid...)
		f(b)
		return b
	}
	cases := map[string][]byte{
		"too short":               valid[:10],
		"section headers cut":     mutate(func(b []byte) { binary.LittleEndian.PutUint16(b[2:4], 100) }),
		"symbol pointer out":      mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[8:12], uint32(len(valid)+8)) }),
		"symbol count overflow":   mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[12:16], 0xffffffff) }),
		"pointer zero w/ symbols": mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[8:12], 0) }),
		"string table truncated":  mutate(func(b []byte) { binary.LittleEndian.PutUint32(b[strPos:strPos+4], uint32(len(valid)+100)) }),
		"malformed long name":     mutate(func(b []byte) { copy(b[sec1:sec1+8], "/x\000\000\000\000\000\000") }),
		"long name offset out":    mutate(func(b []byte) { copy(b[sec1:sec1+8], "/999\000\000\000\000") }),
		"raw range out": mutate(func(b []byte) {
			binary.LittleEndian.PutUint32(b[sec0+20:sec0+24], uint32(len(valid)+16))
		}),
	}
	for name, img := range cases {
		path := filepath.Join(t.TempDir(), "bad.o")
		if err := os.WriteFile(path, img, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := StripCOFFDebug(path); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
