package driver_test

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"kigumi/internal/toolchain/driver"
)

// A corpus runs natively as one program and on the VM as `shards` programs;
// `emit` reads blob `name` through the call `blob(name)` returns.
type teePlatform struct {
	name     string
	dir      string
	imports  []string
	prelude  string
	validate func(*teeVector) error
	emit     func(b *strings.Builder, v teeVector, idx int, blob func(string) string)
	shards   int
}

type teeItem struct {
	suite int
	v     teeVector
}

func teeEmitters(b *strings.Builder, idx int) (func(string) string, func(string)) {
	hexArg := func(s string) string { return fmt.Sprintf("b(%q)", s) }
	emit := func(body string) {
		fmt.Fprintf(b, "    let result%d = %s\n", idx, body)
	}
	return hexArg, emit
}

func teeItems(m *teeManifest) []teeItem {
	var items []teeItem
	for i, suite := range m.Suites {
		for _, v := range suite.Vectors {
			items = append(items, teeItem{suite: i, v: v})
		}
	}
	return items
}

func buildTeeProgram(p *teePlatform, m *teeManifest, items []teeItem) string {
	var prog, body strings.Builder
	for _, line := range p.imports {
		fmt.Fprintf(&prog, "import %s\n", line)
	}
	prog.WriteString(p.prelude)
	used := map[string]string{}
	for idx, it := range items {
		suite := m.Suites[it.suite]
		blob := func(name string) string {
			fn := fmt.Sprintf("blob%d_%s", it.suite, strings.ReplaceAll(name, "-", "_"))
			used[fn] = suite.Blobs[name]
			return fn + "()"
		}
		fmt.Fprintf(&body, "\n    // %s/%s\n", suite.Primitive, it.v.ID)
		p.emit(&body, it.v, idx, blob)
		fmt.Fprintf(&body, "    print %q\n", suite.Primitive+"/"+it.v.ID+"\t${result"+fmt.Sprint(idx)+"}")
	}
	for _, name := range slices.Sorted(maps.Keys(used)) {
		fmt.Fprintf(&prog, "\nfn %s() -> String {\n    %q\n}\n", name, used[name])
	}
	prog.WriteString("\nfn main() -> Void! {\n")
	prog.WriteString(body.String())
	prog.WriteString("}\n")
	return prog.String()
}

// shardTeeItems deals collateral vectors, which cost a full DCAP appraisal on
// the VM, round-robin before the rest.
func shardTeeItems(items []teeItem, n int) [][]teeItem {
	shards := make([][]teeItem, n)
	next := 0
	for _, heavy := range []bool{true, false} {
		for _, it := range items {
			if (it.v.Collateral != nil) == heavy {
				shards[next%n] = append(shards[next%n], it)
				next++
			}
		}
	}
	return shards
}

func loadTeeProgram(t *testing.T, p *teePlatform, source string) (*driver.Module, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(root, "main", "main.kg")
	if err := os.WriteFile(sourcePath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std", Entry: "main/main.kg"})
	if err != nil {
		t.Fatalf("load generated %s program (%s): %v", p.name, sourcePath, err)
	}
	return m, root
}

func runTeeOnVM(t *testing.T, p *teePlatform, corpus *teeManifest) map[string]string {
	t.Helper()
	shards := shardTeeItems(teeItems(corpus), max(p.shards, 1))
	outs := make([]bytes.Buffer, len(shards))
	errs := make([]error, len(shards))
	var wg sync.WaitGroup
	for i, shard := range shards {
		m, root := loadTeeProgram(t, p, buildTeeProgram(p, corpus, shard))
		wg.Go(func() {
			var stderr bytes.Buffer
			code, err := driver.RunWith(m, driver.RunOptions{Cwd: root}, &outs[i], &stderr, []string{"main/main.kg"})
			if err != nil || code != 0 {
				errs[i] = fmt.Errorf("vm shard %d: err %v exit %d\nstderr:\n%s", i, err, code, stderr.String())
			}
		})
	}
	wg.Wait()
	results := map[string]string{}
	for i := range shards {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		maps.Copy(results, parseTeeResults(t, outs[i].String()))
	}
	return results
}

func runTeeConformance(t *testing.T, p *teePlatform) {
	corpus := loadTeeCorpus(t, p)
	vm := runTeeOnVM(t, p, corpus)

	var native map[string]string
	if testCompiler().CCompiler() == nil {
		t.Log("native engine skipped: no C compiler")
	} else {
		m, root := loadTeeProgram(t, p, buildTeeProgram(p, corpus, teeItems(corpus)))
		exe := filepath.Join(root, p.name+"-conformance")
		var buildErr bytes.Buffer
		ok, err := testBuild(m, exe, &buildErr)
		if err != nil || !ok {
			t.Fatalf("native build: %v\n%s", err, buildErr.String())
		}
		cmd := exec.Command(exe)
		cmd.Dir = root
		var out, errOut bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errOut
		if err := cmd.Run(); err != nil {
			t.Fatalf("native run: %v\nstderr:\n%s", err, errOut.String())
		}
		native = parseTeeResults(t, out.String())
	}

	for _, suite := range corpus.Suites {
		for _, v := range suite.Vectors {
			key := suite.Primitive + "/" + v.ID
			t.Run(key, func(t *testing.T) {
				if got, ok := vm[key]; !ok {
					t.Errorf("vm emitted no result")
				} else if got != v.Expected {
					t.Errorf("vm = %q, want %q", got, v.Expected)
				}
				if native == nil {
					return
				}
				if got, ok := native[key]; !ok {
					t.Errorf("native emitted no result")
				} else if got != v.Expected {
					t.Errorf("native = %q, want %q", got, v.Expected)
				}
			})
		}
	}
}
