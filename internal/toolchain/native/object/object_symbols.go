package object

import (
	"debug/elf"
	"debug/pe"
	"fmt"
	"os"
	"strings"
)

// Binding is a symbol's linkage binding in its object file.
type Binding uint8

const (
	BindingUnknown Binding = iota
	BindingLocal
	BindingGlobal
	BindingWeak
	// BindingCommon is a wasm common data symbol; it is a global definition
	// that the linker allocates space for if no strong definition exists.
	BindingCommon
)

// Visibility is a defined symbol's visibility in its object file.
type Visibility uint8

const (
	VisibilityDefault Visibility = iota
	VisibilityInternal
	VisibilityHidden
	VisibilityProtected
)

// Symbol is one symbol of a compiled object, enough to audit a
// freestanding archive's contract with its embedder.
type Symbol struct {
	Name       string
	Defined    bool
	TLS        bool
	Binding    Binding
	Visibility Visibility
}

// SatisfiesUndefined reports whether this symbol is a non-local definition that
// can satisfy another object's undefined reference. Local/static symbols belong
// to their own object and are never visible to the archive's other members.
func (s Symbol) SatisfiesUndefined() bool {
	if !s.Defined {
		return false
	}
	switch s.Binding {
	case BindingGlobal, BindingWeak, BindingCommon:
		return true
	default:
		return false
	}
}

// ReadSymbols reads an ELF (freestanding), PE/COFF (UEFI) or wasm object's
// symbol table; debug/pe also parses a bare .o with no DOS/PE header.
func ReadSymbols(path string) ([]Symbol, error) {
	if data, err := os.ReadFile(path); err == nil && isWasmObject(data) {
		return wasmObjSymbols(data)
	}
	if f, err := elf.Open(path); err == nil {
		defer f.Close()
		return elfObjSymbols(f)
	}
	if f, err := pe.Open(path); err == nil {
		defer f.Close()
		return peObjSymbols(f)
	}
	return nil, fmt.Errorf("%s: not a recognized object format", path)
}

func elfObjSymbols(f *elf.File) ([]Symbol, error) {
	syms, err := f.Symbols()
	if err != nil {
		return nil, err
	}
	out := make([]Symbol, 0, len(syms))
	for _, s := range syms {
		if s.Name == "" {
			continue
		}
		binding := BindingUnknown
		switch elf.ST_BIND(s.Info) {
		case elf.STB_LOCAL:
			binding = BindingLocal
		case elf.STB_GLOBAL:
			binding = BindingGlobal
		case elf.STB_WEAK:
			binding = BindingWeak
		case elf.STB_LOOS: // STB_GNU_UNIQUE
			binding = BindingGlobal
		}
		visibility := VisibilityDefault
		switch elf.ST_VISIBILITY(s.Other) {
		case elf.STV_INTERNAL:
			visibility = VisibilityInternal
		case elf.STV_HIDDEN:
			visibility = VisibilityHidden
		case elf.STV_PROTECTED:
			visibility = VisibilityProtected
		}
		out = append(out, Symbol{
			Name:       s.Name,
			Defined:    s.Section != elf.SHN_UNDEF,
			TLS:        elf.ST_TYPE(s.Info) == elf.STT_TLS,
			Binding:    binding,
			Visibility: visibility,
		})
	}
	return out, nil
}

// peObjSymbols treats section number 0 (IMAGE_SYM_UNDEFINED) as undefined. COFF has no
// per-symbol TLS type like ELF's STT_TLS (32-bit x86 COFF prefixes every C name with an underscore, dropped here); a symbol is TLS if its section is named .tls or .tls$*.
func peObjSymbols(f *pe.File) ([]Symbol, error) {
	out := make([]Symbol, 0, len(f.Symbols))
	decorated := f.Machine == pe.IMAGE_FILE_MACHINE_I386
	for _, s := range f.Symbols {
		if s.Name == "" {
			continue
		}
		if decorated {
			s.Name = strings.TrimPrefix(s.Name, "_")
		}
		tls := false
		if s.SectionNumber > 0 && int(s.SectionNumber) <= len(f.Sections) {
			tls = strings.HasPrefix(f.Sections[s.SectionNumber-1].Name, ".tls")
		}
		binding := BindingLocal
		switch s.StorageClass {
		case 2, 5: // IMAGE_SYM_CLASS_EXTERNAL, IMAGE_SYM_CLASS_EXTERNAL_DEF
			binding = BindingGlobal
		case 105: // IMAGE_SYM_CLASS_WEAK_EXTERNAL
			binding = BindingWeak
		}
		out = append(out, Symbol{
			Name:    s.Name,
			Defined: s.SectionNumber != 0,
			TLS:     tls,
			Binding: binding,
		})
	}
	return out, nil
}
