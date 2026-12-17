package driver

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"kigumi/internal/backend/vm"
)

func (m *Module) DocSnippet(source string) (*Module, error) {
	opts := m.opts
	opts.PackageCache = ""
	opts.DeferParse = false
	opts.NoSettled = true
	n, err := LoadModule(m.Root, opts)
	if err != nil {
		return nil, err
	}
	dir := "__kigumi_doc__"
	for i := 1; n.index.pkgs[docSnippetPath(n.Name, dir)] != nil; i++ {
		dir = fmt.Sprintf("__kigumi_doc_%d__", i)
	}
	path := docSnippetPath(n.Name, dir)
	entry := dir + "/main.kg"
	n.index.pkgs[path] = &indexedPackage{
		path: path,
		dir:  filepath.Join(n.Root, dir),
		files: []*indexedFile{{
			name: "main.kg", display: entry, abs: filepath.Join(n.Root, filepath.FromSlash(entry)),
			src: []byte(source), size: int64(len(source)), loaded: true, overlay: true,
		}},
	}
	n.index.order = append(n.index.order, path)
	n.Entry, n.keyEntry, n.opts.Entry = entry, entry, entry
	n.ExplicitEntry, n.keyExplicit = true, true
	n.allOwn, n.allPackages = false, false
	n.rootDirs, n.rootImports = nil, nil
	if err := n.parseReachable(); err != nil {
		return nil, err
	}
	n.setOrder()
	return n, nil
}

func docSnippetPath(module, dir string) string {
	return strings.TrimPrefix(module+"/"+dir, "/")
}

func RunDocSnippet(m *Module) (string, error) {
	a, err := Analyze(m)
	if err != nil {
		return "", err
	}
	if a.Res.HasErrors() {
		return "", fmt.Errorf("%s", a.Res.Render())
	}
	if err := VMRefusal(a); err != nil {
		return "", err
	}
	var out, errOut docSnippetOutput
	code, err := vm.Run(a.Prog, vm.Options{
		Sandbox: true, SandboxWhat: "documentation snippet",
		StepLimit: 1_000_000, DepthLimit: 256, MemoryLimit: 16 << 20,
		DenySignals: true, DenyExit: true, Stdin: strings.NewReader(""),
	}, &out, &errOut)
	if err != nil {
		return "", err
	}
	if out.overflow || errOut.overflow {
		return "", fmt.Errorf("documentation snippet output exceeds 64 KiB")
	}
	if code != 0 || errOut.buf.Len() != 0 {
		return "", fmt.Errorf("snippet exited with %d; stderr: %s", code, errOut.buf.String())
	}
	return out.buf.String(), nil
}

type docSnippetOutput struct {
	buf      bytes.Buffer
	overflow bool
}

func (b *docSnippetOutput) Write(p []byte) (int, error) {
	if len(p) > (64<<10)-b.buf.Len() {
		b.overflow = true
		return 0, fmt.Errorf("documentation snippet output exceeds 64 KiB")
	}
	return b.buf.Write(p)
}
