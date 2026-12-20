package driver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kigumi/internal/toolchain/driver"
)

const fixedHotPathSrc = `fn main() {
    let names = ["a", "b"]
    let mut xs = Array.empty[Int]()
    for i in 0..100 {
        xs.push(i)
    }
    let mut sum = 0
    for x in &xs {
        sum = sum + x
    }
    print "${names.len()} ${sum}"
}
`

// The plain Array accessors must keep one kind compare for a FixedArray, not a call per element.
func TestFixedArrayReadsStayInlineInArrayAccessors(t *testing.T) {
	t.Parallel()
	if testCompiler().CCompiler() == nil {
		t.Skip("no C compiler")
	}
	objdump, err := exec.LookPath("objdump")
	if err != nil {
		t.Skip("no objdump")
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"hotpath\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "main.kg"), []byte(fixedHotPathSrc), 0o644)
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std})
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "prog")
	var buildErr bytes.Buffer
	if ok, err := driver.BuildWith(m, exe, &buildErr, driver.BuildOptions{}); err != nil || !ok {
		t.Fatalf("build: %v\n%s", err, buildErr.String())
	}
	out, err := exec.Command(objdump, "-d", "--no-show-raw-insn", exe).Output()
	if err != nil {
		t.Skipf("objdump: %v", err)
	}
	text := string(out)
	if strings.Contains(text, "<arr_ready>") {
		t.Errorf("arr_ready is a real function, so every Array element read calls it")
	}
	for _, name := range []string{"rt_iter_at_int", "rt_iter_at", "rt_at"} {
		start := strings.Index(text, "<"+name+">:")
		if start < 0 {
			continue
		}
		body := text[start:]
		if end := strings.Index(body[1:], "\n\n"); end >= 0 {
			body = body[:end+1]
		}
		for _, bad := range []string{"arr_ready", "fixed_ready", "inflated"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s reaches %s", name, bad)
			}
		}
	}
}
