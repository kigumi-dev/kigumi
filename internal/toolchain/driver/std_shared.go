package driver

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"sync"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

// stdReserve is how many source IDs a module's FileStore sets aside for std files, so their numbers do not depend on when user files are parsed.
// 1024 leaves more than twice the std files of today; TestStdFilesStayUnderTheReservation fails well before it runs out.
const stdReserve = 1024

// sharedStd is every std file of one content, parsed once per process: sealed trees whose files hold IDs 1..n in the reserved range.
type sharedStd struct {
	pkgs   map[string]*sharedStdPkg
	files  []*token.File
	failed error
}

type sharedStdPkg struct {
	trees     []*syntax.Tree
	testFiles map[*syntax.Tree]bool
}

type sharedStdEntry struct {
	key   string
	ready chan struct{}
	std   *sharedStd
}

// stdParses keeps the two most recently used std parses; a module holding an evicted one keeps it alive.
var stdParses struct {
	mu      sync.Mutex
	entries []*sharedStdEntry
}

// stdKey names the std content the index sees: file names, display names and the exact bytes (a comment edit must not reuse a parse), in index order.
func (m *Module) stdKey() (string, int, error) {
	h := sha256.New()
	n := 0
	for _, path := range m.index.order {
		ip := m.index.pkgs[path]
		if !ip.std {
			continue
		}
		fmt.Fprintf(h, "pkg=%s\n", path)
		for _, f := range ip.files {
			src, err := m.source(f)
			if err != nil {
				return "", 0, err
			}
			fmt.Fprintf(h, "file=%s|%s|%d|", f.display, f.diagPrefix, len(src))
			h.Write(src)
			n++
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), n, nil
}

// sharedStdFor returns the process-wide parse of this module's std; nil means the module parses its std itself.
func (m *Module) sharedStdFor() (*sharedStd, error) {
	if m.stdShared != nil || m.stdSharedTried {
		return m.stdShared, nil
	}
	m.stdSharedTried = true
	key, n, err := m.stdKey()
	if err != nil || n > stdReserve {
		return nil, err
	}
	entry := getSharedStd(key, func() *sharedStd { return m.parseSharedStd() })
	if entry.failed != nil {
		return nil, entry.failed
	}
	m.stdShared = entry
	return entry, nil
}

func getSharedStd(key string, build func() *sharedStd) *sharedStd {
	for {
		stdParses.mu.Lock()
		var found *sharedStdEntry
		for i, e := range stdParses.entries {
			if e.key == key {
				copy(stdParses.entries[1:i+1], stdParses.entries[:i])
				stdParses.entries[0] = e
				found = e
				break
			}
		}
		if found != nil {
			stdParses.mu.Unlock()
			<-found.ready
			if found.std != nil {
				return found.std
			}
			continue
		}
		e := &sharedStdEntry{key: key, ready: make(chan struct{})}
		kept := append([]*sharedStdEntry{e}, stdParses.entries...)
		if len(kept) > 2 {
			kept = kept[:2:2]
		}
		stdParses.entries = append([]*sharedStdEntry(nil), kept...)
		stdParses.mu.Unlock()
		return buildSharedStd(e, build)
	}
}

func buildSharedStd(e *sharedStdEntry, build func() *sharedStd) *sharedStd {
	done := false
	defer func() {
		if !done {
			stdParses.mu.Lock()
			stdParses.entries = slices.DeleteFunc(stdParses.entries, func(x *sharedStdEntry) bool { return x == e })
			stdParses.mu.Unlock()
		}
		close(e.ready)
	}()
	std := build()
	if std.failed != nil {
		return std
	}
	e.std = std
	done = true
	return std
}

// parseSharedStd parses every indexed std package into sealed trees (modules read them from many goroutines) whose files hold IDs 1..n.
func (m *Module) parseSharedStd() *sharedStd {
	out := &sharedStd{pkgs: map[string]*sharedStdPkg{}}
	store := &token.SourceStore{}
	store.Reserve(stdReserve)
	for _, path := range m.index.order {
		ip := m.index.pkgs[path]
		if !ip.std {
			continue
		}
		pkg := &sharedStdPkg{testFiles: map[*syntax.Tree]bool{}}
		for _, f := range ip.files {
			src, err := m.source(f)
			if err != nil {
				out.failed = err
				return out
			}
			file := token.NewFile(f.display, src)
			if f.diagPrefix != "" {
				file.DisplayName = displayFileName(f.diagPrefix, f.display)
			}
			store.AddAt(token.SourceID(len(out.files)+1), file)
			out.files = append(out.files, file)
			tree := syntax.Parse(file)
			tree.Seal()
			pkg.trees = append(pkg.trees, tree)
			if strings.HasSuffix(f.name, "_test.kg") {
				pkg.testFiles[tree] = true
			}
		}
		out.pkgs[path] = pkg
	}
	return out
}

// parseStdShared publishes ip from the shared parse; ok is false when the module must parse it itself.
func (m *Module) parseStdShared(ip *indexedPackage) (bool, error) {
	std, err := m.sharedStdFor()
	if err != nil || std == nil {
		return false, err
	}
	pkg := std.pkgs[ip.path]
	if pkg == nil {
		return false, nil
	}
	ip.parsed = true
	m.idxStats.PackagesParsed++
	// The module's trees are its own forks of the shared ones: the checker grows them (adopting what the std unit grew) and the store holds their files.
	trees := make([]*syntax.Tree, len(pkg.trees))
	testFiles := map[*syntax.Tree]bool{}
	store := m.fileStore()
	for i, t := range pkg.trees {
		trees[i] = t.Fork()
		store.AddAt(t.File.ID, trees[i].File)
		if pkg.testFiles[t] {
			testFiles[trees[i]] = true
		}
	}
	m.Packages[ip.path] = &Package{Path: ip.path, Dir: ip.dir, Files: trees, TestFiles: testFiles, Std: ip.std, Module: ip.module, ImportPrefixes: ip.importPrefixes, Unavailable: m.offTarget(ip.path, ip.skipped)}
	return true, nil
}
