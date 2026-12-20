package object

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
)

type elfLayout struct {
	order binary.ByteOrder
	is64  bool
	shoff int
	shent int
	shnum int
	shstr int
	phoff int
	phent int
	phnum int
}

type elfSection struct {
	raw     []byte
	name    string
	typ     uint32
	flags   uint64
	offset  uint64
	size    uint64
	link    uint32
	info    uint32
	align   uint64
	entsize uint64
}

const (
	shtSymtab     = 2
	shtRela       = 4
	shtNobits     = 8
	shtRel        = 9
	shtDynsym     = 11
	shfAlloc      = 2
	shnLoreserve  = 0xff00
	maxStripAlign = 1 << 20
)

func (l *elfLayout) word(b []byte, off32, off64 int) uint64 {
	if l.is64 {
		return l.order.Uint64(b[off64:])
	}
	return uint64(l.order.Uint32(b[off32:]))
}

func (l *elfLayout) linkOff() int {
	if l.is64 {
		return 40
	}
	return 24
}

func (l *elfLayout) infoOff() int {
	if l.is64 {
		return 44
	}
	return 28
}

func (l *elfLayout) putWord(b []byte, off32, off64 int, v uint64) {
	if l.is64 {
		l.order.PutUint64(b[off64:], v)
	} else {
		l.order.PutUint32(b[off32:], uint32(v))
	}
}

func parseELFLayout(img []byte) (*elfLayout, error) {
	if len(img) < 16 || !bytes.HasPrefix(img, []byte("\x7fELF")) {
		return nil, fmt.Errorf("not an ELF file")
	}
	class := img[4]
	if class != 1 && class != 2 {
		return nil, fmt.Errorf("ELF class %d is not 32-bit or 64-bit", class)
	}
	var order binary.ByteOrder
	switch img[5] {
	case 1:
		order = binary.LittleEndian
	case 2:
		order = binary.BigEndian
	default:
		return nil, fmt.Errorf("ELF data encoding %d is not little- or big-endian", img[5])
	}
	l := &elfLayout{is64: class == 2, order: order}
	headerSize := uint64(52)
	if l.is64 {
		headerSize = 64
	}
	if uint64(len(img)) < headerSize {
		return nil, fmt.Errorf("ELF header is truncated")
	}
	var shoff, phoff uint64
	if l.is64 {
		phoff, shoff = order.Uint64(img[32:]), order.Uint64(img[40:])
		l.phent = int(order.Uint16(img[54:]))
		l.phnum = int(order.Uint16(img[56:]))
		l.shent = int(order.Uint16(img[58:]))
		l.shnum = int(order.Uint16(img[60:]))
		l.shstr = int(order.Uint16(img[62:]))
	} else {
		phoff, shoff = uint64(order.Uint32(img[28:])), uint64(order.Uint32(img[32:]))
		l.phent = int(order.Uint16(img[42:]))
		l.phnum = int(order.Uint16(img[44:]))
		l.shent = int(order.Uint16(img[46:]))
		l.shnum = int(order.Uint16(img[48:]))
		l.shstr = int(order.Uint16(img[50:]))
	}
	if shoff == 0 || l.shnum == 0 {
		return nil, fmt.Errorf("ELF section table is missing")
	}
	minShent := 40
	if l.is64 {
		minShent = 64
	}
	if l.shent < minShent {
		return nil, fmt.Errorf("ELF section header entry size %d is smaller than %d", l.shent, minShent)
	}
	if l.shstr < 0 || l.shstr >= l.shnum {
		return nil, fmt.Errorf("ELF section name table index %d is outside %d sections", l.shstr, l.shnum)
	}
	shoff, err := boundedOffset(shoff, uint64(l.shnum)*uint64(l.shent), uint64(len(img)), "section table")
	if err != nil {
		return nil, err
	}
	if l.phnum > 0 {
		minPhent := 32
		if l.is64 {
			minPhent = 56
		}
		if l.phent < minPhent {
			return nil, fmt.Errorf("ELF program header entry size %d is smaller than %d", l.phent, minPhent)
		}
		if phoff == 0 {
			return nil, fmt.Errorf("ELF program header table is missing")
		}
	}
	if phoff != 0 || l.phnum != 0 {
		phoff, err = boundedOffset(phoff, uint64(l.phnum)*uint64(l.phent), uint64(len(img)), "program header table")
		if err != nil {
			return nil, err
		}
	}
	l.shoff, l.phoff = int(shoff), int(phoff)
	return l, nil
}

// boundedOffset checks off+size against limit without overflowing and returns
// off as an int only after it is known to fit in the image.
func boundedOffset(off, size, limit uint64, what string) (uint64, error) {
	if off > limit || size > limit-off {
		return 0, fmt.Errorf("ELF %s range %d+%d is outside the file (%d bytes)", what, off, size, limit)
	}
	return off, nil
}

func (l *elfLayout) sections(img []byte) ([]elfSection, error) {
	secs := make([]elfSection, l.shnum)
	for i := range secs {
		b := img[l.shoff+i*l.shent : l.shoff+(i+1)*l.shent]
		s := &secs[i]
		s.raw = append([]byte{}, b...)
		s.typ = l.order.Uint32(b[4:])
		s.flags = l.word(b, 8, 8)
		s.offset = l.word(b, 16, 24)
		s.size = l.word(b, 20, 32)
		s.link = l.order.Uint32(b[l.linkOff():])
		s.info = l.order.Uint32(b[l.infoOff():])
		s.align = l.word(b, 32, 48)
		s.entsize = l.word(b, 36, 56)
		if s.offset > uint64(len(img)) {
			return nil, fmt.Errorf("ELF section %d offset %d is outside the file (%d bytes)", i, s.offset, len(img))
		}
		if s.typ != shtNobits {
			if _, err := boundedOffset(s.offset, s.size, uint64(len(img)), fmt.Sprintf("section %d data", i)); err != nil {
				return nil, err
			}
		}
	}
	names := secs[l.shstr]
	if names.typ == shtNobits {
		return nil, fmt.Errorf("ELF section name table is SHT_NOBITS")
	}
	strtab := img[int(names.offset):int(names.offset+names.size)]
	for i := range secs {
		nameOff := uint64(l.order.Uint32(secs[i].raw[0:4]))
		if nameOff >= uint64(len(strtab)) {
			return nil, fmt.Errorf("ELF section %d name offset %d is outside the string table (%d bytes)", i, nameOff, len(strtab))
		}
		end := bytes.IndexByte(strtab[nameOff:], 0)
		if end < 0 {
			return nil, fmt.Errorf("ELF section %d name is not NUL-terminated", i)
		}
		secs[i].name = string(strtab[nameOff : nameOff+uint64(end)])
	}
	return secs, nil
}

// isDebugSection matches DWARF sections and the debug relocation sections
// that accompany them in relocatable objects.
func isDebugSection(name string) bool {
	base := name
	if strings.HasPrefix(base, ".rela") {
		base = strings.TrimPrefix(base, ".rela")
	} else if strings.HasPrefix(base, ".rel") {
		base = strings.TrimPrefix(base, ".rel")
	}
	return strings.HasPrefix(base, ".debug_") || strings.HasPrefix(base, ".zdebug_") || base == ".gnu_debuglink"
}

// StripDebug removes the DWARF sections of an ELF file and keeps the symbol table.
// Kept sections stay in place when something loaded sits behind them; the rest are packed down.
func StripDebug(path string) error {
	img, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, err := stripELFDebugImage(img)
	if err != nil || out == nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, info.Mode().Perm())
}

func stripELFDebugImage(img []byte) ([]byte, error) {
	l, err := parseELFLayout(img)
	if err != nil {
		return nil, err
	}
	secs, err := l.sections(img)
	if err != nil {
		return nil, err
	}
	keep := make([]int, 0, len(secs))
	remap := map[uint32]uint32{}
	for i, s := range secs {
		if i != 0 && isDebugSection(s.name) {
			continue
		}
		remap[uint32(i)] = uint32(len(keep))
		keep = append(keep, i)
	}
	if len(keep) == len(secs) {
		return nil, nil
	}

	// A kept section may not link to or relocate a removed debug section;
	// mapping those silently to section 0 would corrupt the object.
	for _, i := range keep {
		s := &secs[i]
		if s.link != 0 {
			if _, ok := remap[s.link]; !ok {
				return nil, fmt.Errorf("ELF section %q links to removed section %d", s.name, s.link)
			}
		}
		if (s.typ == shtRel || s.typ == shtRela) && s.info != 0 {
			if _, ok := remap[s.info]; !ok {
				return nil, fmt.Errorf("ELF relocation section %q targets removed section %d", s.name, s.info)
			}
		}
	}

	headerSize := uint64(52)
	if l.is64 {
		headerSize = 64
	}
	// Always retain the ELF header, even when there are no program headers and
	// every allocated section is SHT_NOBITS.
	fixed := headerSize
	if l.phnum > 0 {
		phEnd := uint64(l.phoff) + uint64(l.phnum)*uint64(l.phent)
		fixed = max(fixed, phEnd)
		for i := 0; i < l.phnum; i++ {
			ph := img[l.phoff+i*l.phent:]
			off := l.word(ph, 4, 8)
			size := l.word(ph, 16, 32)
			if _, err := boundedOffset(off, size, uint64(len(img)), fmt.Sprintf("ELF program header %d range", i)); err != nil {
				return nil, err
			}
			fixed = max(fixed, off+size)
		}
	}
	for _, i := range keep {
		if s := secs[i]; s.flags&shfAlloc != 0 && s.typ != shtNobits {
			fixed = max(fixed, s.offset+s.size)
		}
	}
	if fixed > uint64(len(img)) {
		return nil, fmt.Errorf("ELF fixed image range %d is outside the file (%d bytes)", fixed, len(img))
	}

	out := append([]byte{}, img[:int(fixed)]...)
	paddingBudget := max(uint64(len(img)), uint64(1<<20))
	patchSymbols := func(data []byte, s *elfSection) error {
		return l.remapSymbols(data, s, remap)
	}
	for _, i := range keep {
		s := &secs[i]
		if i == 0 || s.typ == shtNobits {
			continue
		}
		end := s.offset + s.size
		if s.offset < fixed && end <= fixed {
			if isSymtabSection(s.typ) && s.size > 0 {
				if err := patchSymbols(out[int(s.offset):int(end)], s); err != nil {
					return nil, err
				}
			}
			continue
		}
		data := img[int(s.offset):int(end)]
		if isSymtabSection(s.typ) {
			data = append([]byte{}, data...)
			if err := patchSymbols(data, s); err != nil {
				return nil, err
			}
		}
		if s.align > 1 {
			if s.align&(s.align-1) != 0 || s.align > maxStripAlign {
				return nil, fmt.Errorf("ELF section %q has unsupported alignment %d", s.name, s.align)
			}
			if rem := uint64(len(out)) % s.align; rem != 0 {
				pad := s.align - rem
				if pad > paddingBudget {
					return nil, fmt.Errorf("ELF section %q alignment padding exceeds limit", s.name)
				}
				paddingBudget -= pad
				out = append(out, make([]byte, int(pad))...)
			}
		}
		l.putWord(s.raw, 16, 24, uint64(len(out)))
		out = append(out, data...)
	}
	for len(out)%8 != 0 {
		out = append(out, 0)
	}
	shoff := len(out)
	for _, i := range keep {
		s := &secs[i]
		if s.link != 0 {
			l.order.PutUint32(s.raw[l.linkOff():], remap[s.link])
		}
		if (s.typ == shtRel || s.typ == shtRela) && s.info != 0 {
			l.order.PutUint32(s.raw[l.infoOff():], remap[s.info])
		}
		out = append(out, s.raw...)
	}

	shstr, ok := remap[uint32(l.shstr)]
	if !ok {
		return nil, fmt.Errorf("ELF section name table %d was removed", l.shstr)
	}
	if l.is64 {
		l.order.PutUint64(out[40:], uint64(shoff))
		l.order.PutUint16(out[60:], uint16(len(keep)))
		l.order.PutUint16(out[62:], uint16(shstr))
	} else {
		l.order.PutUint32(out[32:], uint32(shoff))
		l.order.PutUint16(out[48:], uint16(len(keep)))
		l.order.PutUint16(out[50:], uint16(shstr))
	}
	return out, nil
}

func isSymtabSection(typ uint32) bool {
	return typ == shtSymtab || typ == shtDynsym
}

func (l *elfLayout) remapSymbols(data []byte, s *elfSection, remap map[uint32]uint32) error {
	symSize := uint64(16)
	if l.is64 {
		symSize = 24
	}
	stride := s.entsize
	if stride == 0 {
		stride = symSize
	}
	if stride < symSize {
		return fmt.Errorf("ELF symbol table %q entry size %d is too small", s.name, stride)
	}
	if s.size%stride != 0 {
		return fmt.Errorf("ELF symbol table %q size %d is not a multiple of entry size %d", s.name, s.size, stride)
	}
	shndxOff := 14
	if l.is64 {
		shndxOff = 6
	}
	for off := uint64(0); off < uint64(len(data)); off += stride {
		sym := data[off : off+stride]
		shndx := l.order.Uint16(sym[shndxOff:])
		if shndx == 0 || shndx >= shnLoreserve {
			continue
		}
		if int(shndx) >= l.shnum {
			return fmt.Errorf("ELF symbol section index %d is outside %d sections", shndx, l.shnum)
		}
		next, ok := remap[uint32(shndx)]
		if !ok {
			// The symbol was defined in a removed debug section; leave it undefined instead of
			// pointing at an unrelated kept section.
			next = 0
		}
		l.order.PutUint16(sym[shndxOff:], uint16(next))
	}
	return nil
}
