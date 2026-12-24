package driver_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

// The counts of an IR are a pure function of the fixture, std and this test binary, so they are kept on disk and a rerun skips the front end.
var countsEnv = sync.OnceValue(func() string {
	h := sha256.New()
	exe, _ := os.Executable()
	if f, err := os.Open(exe); err == nil {
		io.Copy(h, f)
		f.Close()
	}
	filepath.WalkDir("../../../std", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(p)
			io.WriteString(h, p)
			h.Write(data)
		}
		return nil
	})
	fmt.Fprintf(h, "%v", testCompiler().Host)
	for _, c := range testCompiler().CCompiler() {
		io.WriteString(h, c)
	}
	return hex.EncodeToString(h.Sum(nil))
})

func countsCacheDir() string {
	if os.Getenv("KIGUMI_TEST_CACHE") == "off" {
		return ""
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "kigumi-test", "counts")
}

func countsKey(fixturePath string, sites []string) string {
	data, err := os.ReadFile(fixturePath)
	if err != nil {
		return ""
	}
	sort.Strings(sites)
	h := sha256.New()
	io.WriteString(h, countsEnv())
	io.WriteString(h, strings.Join(sites, "\x00"))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// cachedCounts returns the counts stored for key, or computes and stores them.
func cachedCounts(key string, compute func() map[string]int) map[string]int {
	dir := countsCacheDir()
	if dir == "" || key == "" {
		return compute()
	}
	file := filepath.Join(dir, key+".json")
	if data, err := os.ReadFile(file); err == nil {
		var got map[string]int
		if json.Unmarshal(data, &got) == nil {
			return got
		}
	}
	got := compute()
	if data, err := json.Marshal(got); err == nil && os.MkdirAll(dir, 0o755) == nil {
		if tmp, err := os.CreateTemp(dir, "tmp"); err == nil {
			tmp.Write(data)
			tmp.Close()
			if os.Rename(tmp.Name(), file) != nil {
				os.Remove(tmp.Name())
			}
		}
	}
	return got
}

func TestCountsCacheKeepsAndInvalidates(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	fx := filepath.Join(t.TempDir(), "a.txtar")
	os.WriteFile(fx, []byte("one"), 0o644)
	calls := 0
	compute := func() map[string]int { calls++; return map[string]int{"rt_retain": calls} }
	sites := []string{"rt_retain=x"}
	first := cachedCounts(countsKey(fx, sites), compute)
	again := cachedCounts(countsKey(fx, sites), compute)
	if calls != 1 || first["rt_retain"] != 1 || again["rt_retain"] != 1 {
		t.Fatalf("second lookup recomputed: calls=%d first=%v again=%v", calls, first, again)
	}
	os.WriteFile(fx, []byte("two"), 0o644)
	if got := cachedCounts(countsKey(fx, sites), compute); calls != 2 || got["rt_retain"] != 2 {
		t.Fatalf("an edited fixture reused the old counts: calls=%d %v", calls, got)
	}
	if cachedCounts(countsKey(fx, []string{"rt_retain=y"}), compute); calls != 3 {
		t.Fatalf("a changed pattern reused the old counts: calls=%d", calls)
	}
}
