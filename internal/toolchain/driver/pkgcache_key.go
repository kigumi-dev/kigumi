package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"maps"
	"os"
	"slices"
	"strings"

	"kigumi/internal/backend/llgen"
	opdef "kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/version"
)

// keyVersion moves when the key or artifact encoding changes, so older entries stop matching.
const keyVersion = 3

// pkgGraph is the import graph of the packages a key covers: own and dependency packages reachable from the roots, with same-module cycles collapsed into one component each.
type pkgGraph struct {
	nodes      []string
	deps       map[string][]string
	unresolved map[string][]string
	sccs       [][]string
	sccOf      map[string]int
	// closures memoizes each SCC's dependency closure for this immutable graph.
	closures map[int][]string
	// entry is the entry state every package key carries: an explicit entry file, "cmd" when a cmd/ package moves the entry itself, or "" for the module's own script files.
	entry string
}

// keyGraph walks the roots through scanned imports, never the parse, so an unparsed and a parsed load key the same way.
func (m *Module) keyGraph() (*pkgGraph, error) {
	reached, err := m.reach(m.rootPackages(), false, true)
	if err != nil {
		return nil, err
	}
	g := &pkgGraph{deps: map[string][]string{}, unresolved: map[string][]string{}, sccOf: map[string]int{}, closures: map[int][]string{}}
	switch {
	case m.keyExplicit:
		g.entry = "explicit:" + m.keyEntry
	case m.derivedCmd():
		g.entry = "cmd"
	}
	for _, p := range reached {
		if ip := m.index.pkgs[p]; ip != nil && !ip.std {
			g.nodes = append(g.nodes, p)
		}
	}
	for _, p := range g.nodes {
		imps, err := m.importsOf(p, true)
		if err != nil {
			return nil, err
		}
		for _, imp := range imps {
			switch ip := m.index.pkgs[imp]; {
			case ip == nil:
				g.unresolved[p] = append(g.unresolved[p], imp)
			case !ip.std:
				g.deps[p] = append(g.deps[p], imp)
			}
		}
	}
	g.sccs = packageSCCs(g.nodes, g.deps)
	for i, comp := range g.sccs {
		for _, p := range comp {
			g.sccOf[p] = i
		}
	}
	return g, nil
}

// The compiler identity and runtime ABI are reached through variables so a test can move them.
var (
	compilerIdentity = version.Current
	runtimeAbi       = defaultRuntimeAbi
	executablePath   = os.Executable
)

func defaultRuntimeAbi() string { return llgen.CurrentAbiFingerprint(version.AbiRevision, nil) }

// cacheEnv hashes everything outside the sources that a cached result depends on: compiler build, target and profile, availability limits, and the runtime ABI.
func (m *Module) cacheEnv() string {
	h := sha256.New()
	p := compilerIdentity()
	fmt.Fprintf(h, "key%d|%s|%s|%v|%s|", keyVersion, p.Release, p.Commit, p.Dirty, p.GoVersion)
	if exe, err := executablePath(); err == nil {
		if st, err := os.Stat(exe); err == nil {
			fmt.Fprintf(h, "exe=%d,%d|", st.Size(), st.ModTime().UnixNano())
		}
	}
	fmt.Fprintf(h, "%s|%+v|small=%t|", targetIdentity(m.target), m.target, m.sizeMin)
	fmt.Fprintf(h, "deny=%s|ceil=%s|art=%s|test=%v|verify=%v|", strings.Join(slices.Sorted(slices.Values(m.deny)), ","), m.ceiling, m.artifactName, m.test, m.verifyPasses)
	fmt.Fprintf(h, "isr=%s|%s|", sem.InterruptKey(m.Manifest.Interrupt, m.depInterrupt), opdef.IsrContracts.IsrVersion())
	fmt.Fprintf(h, "module=%s|resolution=%s|abi=%s", m.Name, m.resolutionIdentity(), runtimeAbi())
	return hex.EncodeToString(h.Sum(nil))
}

// stdDigest hashes every std file: user code reaches std implicitly, so any std edit invalidates every package key.
func (m *Module) stdDigest() (string, error) {
	h := sha256.New()
	for _, path := range m.index.order {
		ip := m.index.pkgs[path]
		if !ip.std {
			continue
		}
		if err := m.writeFiles(h, ip); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (m *Module) writeFiles(h hash.Hash, ip *indexedPackage) error {
	for _, f := range ip.files {
		if err := m.scan(f); err != nil {
			return err
		}
		fmt.Fprintf(h, "file=%s:%s\n", f.display, f.hash)
	}
	return nil
}

// packageKey addresses a record by the sources of path and its component, the artifacts it imports, the entry state and the environment.
func (m *Module) packageKey(g *pkgGraph, path, env, std string, digests map[string]string) (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "env=%s\nstd=%s\npkg=%s\nentry=%s\n", env, std, path, g.entry)
	comp := g.sccs[g.sccOf[path]]
	for _, member := range comp {
		fmt.Fprintf(h, "member=%s\n", member)
		if err := m.writeFiles(h, m.index.pkgs[member]); err != nil {
			return "", err
		}
	}
	for _, dep := range g.closure(path) {
		fmt.Fprintf(h, "dep=%s:%s\n", dep, digests[dep])
	}
	for _, member := range comp {
		for _, miss := range g.unresolved[member] {
			fmt.Fprintf(h, "unresolved=%s\n", miss)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// derivedCmd says a cmd/ package exists: defaultEntry then leaves the
// module's script entry choice to the cmd/ packages, each its own entry in
// semModule.
func (m *Module) derivedCmd() bool {
	for _, path := range m.index.order {
		if ip := m.index.pkgs[path]; !ip.std && ip.module == "" && strings.HasPrefix(m.Rel(path), "cmd/") {
			return true
		}
	}
	return false
}

// closure lists every package path reaches through imports: a distant public type can decide a layout that flows through an intermediate package.
func (g *pkgGraph) closure(path string) []string {
	si := g.sccOf[path]
	if out, ok := g.closures[si]; ok {
		return out
	}
	seen := map[string]bool{}
	queue := slices.Clone(g.sccs[si])
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, dep := range g.deps[cur] {
			if g.sccOf[dep] == si || seen[dep] {
				continue
			}
			seen[dep] = true
			queue = append(queue, dep)
		}
	}
	out := slices.Sorted(maps.Keys(seen))
	if g.closures == nil {
		g.closures = map[int][]string{}
	}
	g.closures[si] = out
	return out
}
