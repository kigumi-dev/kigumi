package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	buildconfig "kigumi/internal/toolchain/config"
	"kigumi/internal/toolchain/version"
)

func TestPackageSCCsCollapseCyclesDependenciesFirst(t *testing.T) {
	t.Parallel()
	deps := map[string][]string{"a": {"b"}, "b": {"a"}, "c": {"a"}, "d": nil}
	got := packageSCCs([]string{"c", "a", "d", "b"}, deps)
	want := [][]string{{"a", "b"}, {"c"}, {"d"}}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestPackageKeyCachesCycleAndDiamondClosures(t *testing.T) {
	t.Parallel()
	deps := map[string][]string{
		"top":   {"mid", "other", "a"},
		"mid":   {"leaf"},
		"other": {"leaf"},
		"a":     {"b", "tail"},
		"b":     {"a"},
		"tail":  {"leaf"},
	}
	nodes := []string{"top", "mid", "other", "a", "b", "leaf", "tail"}
	order := []string{"a", "b", "leaf", "mid", "other", "tail", "top"}
	g := &pkgGraph{deps: deps, sccs: packageSCCs(nodes, deps), sccOf: map[string]int{}, closures: map[int][]string{}}
	for i, comp := range g.sccs {
		for _, p := range comp {
			g.sccOf[p] = i
		}
	}
	want := map[string][]string{
		"top":   {"a", "b", "leaf", "mid", "other", "tail"},
		"mid":   {"leaf"},
		"other": {"leaf"},
		"a":     {"leaf", "tail"},
		"b":     {"leaf", "tail"},
		"tail":  {"leaf"},
	}
	for path, w := range want {
		if got := g.closure(path); !slices.Equal(got, w) {
			t.Errorf("closure(%s) = %v, want %v", path, got, w)
		}
	}
	a, b := g.closure("a"), g.closure("b")
	if len(a) == 0 || &a[0] != &b[0] {
		t.Fatal("paths in one SCC must share the cached closure")
	}
	if _, ok := g.closures[g.sccOf["leaf"]]; ok {
		t.Fatal("an SCC's closure must cache only when asked")
	}

	pkgs := map[string]*indexedPackage{}
	for _, n := range nodes {
		pkgs[n] = &indexedPackage{path: n, files: []*indexedFile{{display: n + ".kg", hash: "h_" + n, scanned: true}}}
	}
	m := &Module{index: &pkgIndex{pkgs: pkgs, order: order}}
	digests := map[string]string{}
	for i, n := range nodes {
		digests[n] = fmt.Sprintf("%016x", i+1)
	}
	for _, path := range order {
		got, err := m.packageKey(g, path, "env", "std", digests)
		if err != nil {
			t.Fatal(err)
		}
		if again, err := m.packageKey(g, path, "env", "std", digests); err != nil || again != got {
			t.Fatalf("packageKey(%s) changed across cached calls: %q vs %q (%v)", path, got, again, err)
		}
		if wantKey := referencePackageKey(m, g, path, "env", "std", digests); got != wantKey {
			t.Errorf("packageKey(%s) = %s, want %s", path, got, wantKey)
		}
	}
}

func referencePackageKey(m *Module, g *pkgGraph, path, env, std string, digests map[string]string) string {
	closure := func(path string) []string {
		seen := map[string]bool{}
		queue := slices.Clone(g.sccs[g.sccOf[path]])
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, dep := range g.deps[cur] {
				if g.sccOf[dep] == g.sccOf[path] || seen[dep] {
					continue
				}
				seen[dep] = true
				queue = append(queue, dep)
			}
		}
		out := make([]string, 0, len(seen))
		for dep := range seen {
			out = append(out, dep)
		}
		slices.Sort(out)
		return out
	}
	h := sha256.New()
	fmt.Fprintf(h, "env=%s\nstd=%s\npkg=%s\nentry=%s\n", env, std, path, g.entry)
	comp := g.sccs[g.sccOf[path]]
	for _, member := range comp {
		fmt.Fprintf(h, "member=%s\n", member)
		for _, f := range m.index.pkgs[member].files {
			fmt.Fprintf(h, "file=%s:%s\n", f.display, f.hash)
		}
	}
	for _, dep := range closure(path) {
		fmt.Fprintf(h, "dep=%s:%s\n", dep, digests[dep])
	}
	for _, member := range comp {
		for _, miss := range g.unresolved[member] {
			fmt.Fprintf(h, "unresolved=%s\n", miss)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestCacheEnvCoversTargetAndFeatureFlags(t *testing.T) {
	t.Parallel()
	base := func() *Module { return &Module{target: buildconfig.HostTarget()} }
	want := base().cacheEnv()
	if base().cacheEnv() != want {
		t.Fatal("the environment hash is deterministic")
	}
	variants := map[string]func(m *Module){
		"os":            func(m *Module) { m.target.OS = "freebsd" },
		"arch":          func(m *Module) { m.target.Arch = "arm64" },
		"allocator":     func(m *Module) { m.target.Allocator = "none" },
		"profile":       func(m *Module) { m.target.Profile = "recoverable-only" },
		"blocking":      func(m *Module) { m.target.BlockingExecutor = "isr" },
		"stack":         func(m *Module) { m.target.StrictStack = true },
		"deny":          func(m *Module) { m.deny = []string{"std/net"} },
		"ceiling":       func(m *Module) { m.ceiling = "core" },
		"artifact":      func(m *Module) { m.artifactName = "kernel" },
		"test":          func(m *Module) { m.test = true },
		"verify passes": func(m *Module) { m.verifyPasses = true },
	}
	for name, change := range variants {
		m := base()
		change(m)
		if m.cacheEnv() == want {
			t.Errorf("%s must change the environment hash", name)
		}
	}
}

func TestCacheEnvMovesWithCompilerAndRuntimeAbi(t *testing.T) {
	// Mutates the package-level identity hooks, so it must not run beside
	// parallel tests that hash the environment.
	m := &Module{target: buildconfig.HostTarget()}
	base := m.cacheEnv()
	defer func(c func() version.Provenance, a func() string, e func() (string, error)) {
		compilerIdentity, runtimeAbi, executablePath = c, a, e
	}(compilerIdentity, runtimeAbi, executablePath)

	compilerIdentity = func() version.Provenance { p := version.Current(); p.Release += "-next"; return p }
	if m.cacheEnv() == base {
		t.Error("a compiler release must change the environment hash")
	}
	compilerIdentity = func() version.Provenance { p := version.Current(); p.Commit += "x"; return p }
	if m.cacheEnv() == base {
		t.Error("a compiler commit must change the environment hash")
	}
	compilerIdentity = version.Current

	runtimeAbi = func() string { return "another-abi" }
	if m.cacheEnv() == base {
		t.Error("a runtime ABI change must change the environment hash")
	}
	runtimeAbi = defaultRuntimeAbi

	dir := t.TempDir()
	exe := filepath.Join(dir, "kigumi")
	executablePath = func() (string, error) { return exe, nil }
	os.WriteFile(exe, []byte("one"), 0o755)
	first := m.cacheEnv()
	os.WriteFile(exe, []byte("another binary"), 0o755)
	if m.cacheEnv() == first {
		t.Error("a rebuilt compiler binary must change the environment hash")
	}
}

func TestPackageCachePrunesOldestOnceOverLimit(t *testing.T) {
	c := newPackageCache(t.TempDir())
	c.limit = 4000
	var digests []string
	for i := range 40 {
		d, _, ok := c.putAPI([]byte(strings.Repeat("x", 200) + fmt.Sprint(i)))
		if !ok {
			t.Fatal("write failed")
		}
		digests = append(digests, d)
		os.Chtimes(c.path("api", d), time.Now(), time.Now().Add(time.Duration(i)*time.Second-time.Minute))
	}
	c.prune()
	if c.stats.Pruned == 0 {
		t.Fatal("an over-limit store must prune")
	}
	var left int64
	filepath.WalkDir(filepath.Join(c.dir, "api"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			st, _ := d.Info()
			left += st.Size()
		}
		return nil
	})
	if left > c.limit {
		t.Errorf("store is %d bytes after pruning, limit %d", left, c.limit)
	}
	if c.hasAPI(digests[0]) {
		t.Error("the oldest artifact must go first")
	}
	if !c.hasAPI(digests[len(digests)-1]) {
		t.Error("the newest artifact must stay")
	}
}

func TestPackageCacheKeepsStoreUnderLimit(t *testing.T) {
	t.Parallel()
	c := newPackageCache(t.TempDir())
	c.limit = 6000
	for i := range 200 {
		c.putAPI([]byte(strings.Repeat("y", 300) + fmt.Sprint(i)))
	}
	if c.stats.Pruned == 0 {
		t.Error("a long run of writes must prune without an explicit call")
	}
}
