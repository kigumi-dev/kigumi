// Package object rewrites linkable objects; this file drops COFF debug sections that carry a
// temp path in S_OBJNAME.
package object

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"strconv"
)

// StripCOFFDebug removes the contents of every .debug section from a COFF object while leaving
// its section header in place. COFF symbol indices and section numbers stay valid, so callers can
// rewrite an object in place without renumbering symbols.
func StripCOFFDebug(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) < 20 {
		return fmt.Errorf("coff: file is too short")
	}
	nsec := int(binary.LittleEndian.Uint16(data[2:4]))
	hdr := 20 + nsec*40
	if hdr > len(data) {
		return fmt.Errorf("coff: section headers are truncated")
	}
	u32 := func(off int) uint32 { return binary.LittleEndian.Uint32(data[off : off+4]) }
	put := func(out []byte, off int, v uint32) { binary.LittleEndian.PutUint32(out[off:off+4], v) }
	aligned := func(out []byte) []byte {
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		return out
	}
	copyRange := func(out []byte, ptr, size uint32) ([]byte, error) {
		start := uint64(ptr)
		end := start + uint64(size)
		if start > uint64(len(data)) || end < start || end > uint64(len(data)) {
			return out, fmt.Errorf("coff: section range %d+%d is outside the file", start, size)
		}
		return append(out, data[int(start):int(end)]...), nil
	}

	symPtr := u32(8)
	symCount := u32(12)
	var symEnd, strEnd uint64
	var strtab []byte
	if symPtr != 0 {
		if uint64(symPtr) > uint64(len(data)) {
			return fmt.Errorf("coff: symbol table pointer %d is outside the file", symPtr)
		}
		symEnd = uint64(symPtr) + uint64(symCount)*18
		if symEnd > uint64(len(data)) {
			return fmt.Errorf("coff: symbol table is truncated")
		}
		strEnd = symEnd
		if symEnd+4 <= uint64(len(data)) {
			strSize := uint64(binary.LittleEndian.Uint32(data[symEnd : symEnd+4]))
			if strSize < 4 {
				return fmt.Errorf("coff: malformed string table size %d", strSize)
			}
			if strSize > uint64(len(data))-symEnd {
				return fmt.Errorf("coff: string table is truncated")
			}
			strEnd = symEnd + strSize
			strtab = data[symEnd:strEnd]
		}
	} else if symCount != 0 {
		return fmt.Errorf("coff: symbol table pointer is zero with %d symbols", symCount)
	}

	resolveSectionName := func(raw []byte) (string, error) {
		end := len(raw)
		if i := bytes.IndexByte(raw, 0); i >= 0 {
			end = i
		}
		name := string(raw[:end])
		if len(name) == 0 || name[0] != '/' {
			return name, nil
		}
		if len(name) < 2 || name[1] < '0' || name[1] > '9' {
			return "", fmt.Errorf("coff: malformed long section name %q", name)
		}
		off, err := strconv.ParseUint(name[1:], 10, 32)
		if err != nil {
			return "", fmt.Errorf("coff: malformed long section name %q", name)
		}
		if len(strtab) < 4 || off < 4 || off >= uint64(len(strtab)) {
			return "", fmt.Errorf("coff: long section name offset %d is outside the string table", off)
		}
		rest := strtab[off:]
		if i := bytes.IndexByte(rest, 0); i >= 0 {
			return string(rest[:i]), nil
		}
		return "", fmt.Errorf("coff: long section name at offset %d is not NUL-terminated", off)
	}

	debugSec := make([]bool, nsec)
	for i := 0; i < nsec; i++ {
		h := 20 + i*40
		name, err := resolveSectionName(data[h : h+8])
		if err != nil {
			return err
		}
		debugSec[i] = len(name) >= 6 && name[:6] == ".debug"
	}

	out := append([]byte{}, data[:hdr]...)
	put(out, 4, 0) // TimeDateStamp
	// Section headers are copied as-is, then each kept section's data is appended compactly.
	for i := 0; i < nsec; i++ {
		h := 20 + i*40
		if debugSec[i] {
			put(out, h+16, 0) // SizeOfRawData
			put(out, h+20, 0) // PointerToRawData
			put(out, h+24, 0) // PointerToRelocations
			put(out, h+28, 0) // PointerToLineNumbers
			put(out, h+32, 0) // NumberOfRelocations + NumberOfLinenumbers
			continue
		}
		rawSize, rawPtr := u32(h+16), u32(h+20)
		if rawSize == 0 {
			put(out, h+20, 0)
		}
		if rawSize > 0 && rawPtr != 0 {
			out = aligned(out)
			put(out, h+20, uint32(len(out)))
			out, err = copyRange(out, rawPtr, rawSize)
			if err != nil {
				return err
			}
		}
		relPtr, numRel := u32(h+24), binary.LittleEndian.Uint16(data[h+32:h+34])
		if numRel == 0 {
			put(out, h+24, 0)
		}
		if numRel > 0 && relPtr != 0 {
			out = aligned(out)
			put(out, h+24, uint32(len(out)))
			out, err = copyRange(out, relPtr, uint32(numRel)*10)
			if err != nil {
				return err
			}
		}
		linePtr, numLine := u32(h+28), binary.LittleEndian.Uint16(data[h+34:h+36])
		if numLine == 0 {
			put(out, h+28, 0)
		}
		if numLine > 0 && linePtr != 0 {
			out = aligned(out)
			put(out, h+28, uint32(len(out)))
			out, err = copyRange(out, linePtr, uint32(numLine)*6)
			if err != nil {
				return err
			}
		}
	}

	if symPtr != 0 {
		out = aligned(out)
		symOut := len(out)
		put(out, 8, uint32(symOut))
		put(out, 12, symCount)
		// Copy both symbol records and the following string table even when NumberOfSymbols is
		// zero: long section names still refer into that string table.
		out = append(out, data[int(symPtr):int(strEnd)]...)
		// Section symbols carry a checksum of the raw bytes we removed; zero it so the
		// stripped object no longer depends on the debug section's old contents.
		for i := uint64(0); i < uint64(symCount); {
			off := uint64(symOut) + i*18
			if off+18 > uint64(len(out)) {
				return fmt.Errorf("coff: auxiliary symbol is truncated")
			}
			aux := uint64(out[off+17])
			sec := int(int16(binary.LittleEndian.Uint16(out[off+12 : off+14])))
			if out[off+16] == 3 && aux > 0 && sec > 0 && sec <= nsec && debugSec[sec-1] {
				a := off + 18
				if a+12 <= uint64(len(out)) {
					copy(out[a:a+12], make([]byte, 12))
				}
			}
			i += 1 + aux
		}
	} else {
		put(out, 8, 0)
		put(out, 12, 0)
	}
	return os.WriteFile(path, out, 0o644)
}
