package token

// SourceID identifies a source file across a compilation; 0 means the file
// was never registered (a throwaway parse) and resolves to itself.
type SourceID uint32

// SourceStore hands out SourceIDs and finds files by them.
type SourceStore struct {
	files    []*File
	reserved int
}

// Reserve sets aside the first n IDs for files placed with AddAt (the std files), so the IDs Add hands out do not depend on when those arrive.
// It must be called before any Add.
func (s *SourceStore) Reserve(n int) {
	if len(s.files) > n {
		panic("token: Reserve after Add")
	}
	s.reserved = n
	s.files = append(s.files, make([]*File, n-len(s.files))...)
}

// Reserved is how many leading IDs are set aside.
func (s *SourceStore) Reserved() int { return s.reserved }

// AddAt registers f under an ID inside the reserved range.
func (s *SourceStore) AddAt(id SourceID, f *File) {
	if id == 0 || int(id) > s.reserved {
		panic("token: AddAt outside the reserved IDs")
	}
	s.files[id-1] = f
	if f.ID != id {
		f.ID = id
	}
}

// Prefix is a store holding only the reserved IDs, so a std unit can be built without the caller's own files.
func (s *SourceStore) Prefix() *SourceStore {
	return &SourceStore{files: append([]*File(nil), s.files[:s.reserved]...), reserved: s.reserved}
}

// Add registers f and stamps its ID; a file already registered keeps it.
func (s *SourceStore) Add(f *File) SourceID {
	if f.ID != 0 && int(f.ID) <= len(s.files) && s.files[f.ID-1] == f {
		return f.ID
	}
	s.files = append(s.files, f)
	f.ID = SourceID(len(s.files))
	return f.ID
}

func (s *SourceStore) File(id SourceID) *File {
	if id == 0 || int(id) > len(s.files) {
		return nil
	}
	return s.files[id-1]
}

func (s *SourceStore) Len() int { return len(s.files) }

// Source lets a store resolve diagnostic locations (diag.Sources).
func (s *SourceStore) Source(id SourceID) *File { return s.File(id) }

// Source lets a lone file resolve its own locations: an unregistered
// location (0) or its own ID.
func (f *File) Source(id SourceID) *File {
	if id == 0 || id == f.ID {
		return f
	}
	return nil
}

// Clone returns a store with the same files at the same IDs, so a check can add its own files without disturbing the original.
func (s *SourceStore) Clone() *SourceStore {
	return &SourceStore{files: append([]*File(nil), s.files...), reserved: s.reserved}
}
