package driver_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

// A platform corpus is compiled into one program and run on the VM and the
// native backend. Malformed and forged vectors expect the exact error code,
// so a parser that starts accepting them fails here.
type teePlatform struct {
	name     string
	dir      string
	imports  []string
	prelude  string
	validate func(*teeVector) error
	emit     func(b *strings.Builder, v teeVector, idx int)
}

func teeEmitters(b *strings.Builder, idx int) (func(string) string, func(string)) {
	hexArg := func(s string) string { return fmt.Sprintf("b(%q)", s) }
	emit := func(body string) {
		fmt.Fprintf(b, "    let result%d = %s\n", idx, body)
	}
	return hexArg, emit
}

func buildTeeProgram(p *teePlatform, m *teeManifest) string {
	var prog strings.Builder
	for _, line := range p.imports {
		fmt.Fprintf(&prog, "import %s\n", line)
	}
	prog.WriteString(p.prelude)
	prog.WriteString("\nfn main() -> Void! {\n")
	idx := 0
	for _, suite := range m.Suites {
		for _, v := range suite.Vectors {
			fmt.Fprintf(&prog, "\n    // %s/%s\n", suite.Primitive, v.ID)
			p.emit(&prog, v, idx)
			fmt.Fprintf(&prog, "    print %q\n", suite.Primitive+"/"+v.ID+"\t${result"+fmt.Sprint(idx)+"}")
			idx++
		}
	}
	prog.WriteString("}\n")
	return prog.String()
}

func runTeeConformance(t *testing.T, p *teePlatform) {
	corpus := loadTeeCorpus(t, p)
	source := buildTeeProgram(p, corpus)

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

	var vmOut, vmErr bytes.Buffer
	code, err := driver.RunWith(m, driver.RunOptions{Cwd: root}, &vmOut, &vmErr, []string{"main/main.kg"})
	if err != nil || code != 0 {
		t.Fatalf("vm run: err %v exit %d\nstderr:\n%s", err, code, vmErr.String())
	}
	vm := parseTeeResults(t, vmOut.String())

	var native map[string]string
	if testCompiler().CCompiler() == nil {
		t.Log("native engine skipped: no C compiler")
	} else {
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
			v := v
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
