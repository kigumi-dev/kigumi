package lsp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

func validManifestText() string {
	return "Module {\n    name: \"app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"
}

func openScript(t *testing.T, src string) (*Server, context.Context, uri.URI, *memClient) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "main.kg")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	s, ctx, c := startServer(t, root, 0)
	doc := uri.File(path)
	openDoc(s, ctx, doc, 1, src)
	return s, ctx, doc, c
}

func lastPub(c *memClient, u uri.URI) *protocol.PublishDiagnosticsParams {
	pubs := c.published(u)
	if len(pubs) == 0 {
		return nil
	}
	return pubs[len(pubs)-1]
}

func completeAt(t *testing.T, s *Server, ctx context.Context, doc uri.URI, p protocol.Position) map[string]protocol.CompletionItem {
	t.Helper()
	out, err := s.Completion(ctx, &protocol.CompletionParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: protocol.TextDocumentIdentifier{URI: doc}, Position: p}})
	if err != nil {
		t.Fatal(err)
	}
	items := map[string]protocol.CompletionItem{}
	for _, it := range out.(protocol.CompletionItemSlice) {
		items[it.Label] = it
	}
	return items
}

func completionNames(items map[string]protocol.CompletionItem) []string {
	out := make([]string, 0, len(items))
	for name := range items {
		out = append(out, name)
	}
	return out
}

func decodeSemanticRows(data []uint32) [][5]uint32 {
	var out [][5]uint32
	line, char := uint32(0), uint32(0)
	for i := 0; i+4 < len(data); i += 5 {
		dl, dc, length, typ, mods := data[i], data[i+1], data[i+2], data[i+3], data[i+4]
		if dl > 0 {
			line += dl
			char = dc
		} else {
			char += dc
		}
		out = append(out, [5]uint32{line, char, length, typ, mods})
	}
	return out
}

func TestSignatureHelpClosedCallIgnoresParensInLiteralsAndComments(t *testing.T) {
	src := "fn take(s: String) -> Int {\n    1\n}\n\nlet a = take(\"(\")\nlet b = take(/* ( */ \"x\")\nlet marker = 1\n"
	s, ctx, doc, _ := openScript(t, src)
	if help, err := s.SignatureHelp(ctx, &protocol.SignatureHelpParams{TextDocumentPositionParams: at(doc, pos(t, src, "take(", 1, 5))}); err != nil || help == nil {
		t.Fatalf("signature help inside the call: %v %+v", err, help)
	}
	if help, err := s.SignatureHelp(ctx, &protocol.SignatureHelpParams{TextDocumentPositionParams: at(doc, pos(t, src, "let marker", 0, 4))}); err != nil || help != nil {
		t.Fatalf("stale signature after closed calls: %v %+v", err, help)
	}
}

func TestSignatureLabelContainsParameterLabels(t *testing.T) {
	for _, src := range []string{
		"fn echo(value:Int)->Int {\n    value\n}\n\nlet x = echo(",
		"fn echo(value : Int)->Int {\n    value\n}\n\nlet x = echo(",
		"fn echo(value:Int, count:Int = 2)->Int {\n    value + count\n}\n\nlet x = echo(",
	} {
		s, ctx, doc, _ := openScript(t, src)
		help, err := s.SignatureHelp(ctx, &protocol.SignatureHelpParams{TextDocumentPositionParams: at(doc, pos(t, src, "echo(", 1, 5))})
		if err != nil || help == nil || len(help.Signatures) != 1 {
			t.Fatalf("signature help: %v %+v", err, help)
		}
		sig := help.Signatures[0]
		if len(sig.Parameters) == 0 {
			t.Fatalf("no parameters: %+v", sig)
		}
		for _, p := range sig.Parameters {
			label, ok := p.Label.(protocol.String)
			if !ok {
				t.Fatalf("parameter label is not a string: %#v", p.Label)
			}
			if !strings.Contains(sig.Label, string(label)) {
				t.Fatalf("parameter label %q is not a substring of %q", label, sig.Label)
			}
		}
	}
}

func TestMemberCompletionAppliesPackageVisibility(t *testing.T) {
	lib := "pub type Item = {\n    pub name Int\n    secret Int\n}\n\npub fn Item.pubGet(self) -> Int {\n    self.secret\n}\n\nfn Item.privGet(self) -> Int {\n    self.secret\n}\n\npub fn make() -> Item {\n    Item { name: 1, secret: 2 }\n}\n"
	t.Run("other package", func(t *testing.T) {
		mainSrc := "import {make} from app/lib\n\nfn use() -> Int {\n    let item = make()\n    item.\n    0\n}\n"
		root := writeModule(t, map[string]string{
			"mod.kg":       validManifestText(),
			"lib/lib.kg":   lib,
			"main/main.kg": mainSrc,
		})
		s, ctx, _ := startServer(t, root, 0)
		doc := uri.File(filepath.Join(root, "main", "main.kg"))
		openDoc(s, ctx, doc, 1, mainSrc)
		items := completeAt(t, s, ctx, doc, pos(t, mainSrc, "item.", 0, 5))
		for _, want := range []string{"name", "pubGet"} {
			if _, ok := items[want]; !ok {
				t.Errorf("public member %q missing: %v", want, completionNames(items))
			}
		}
		for _, hidden := range []string{"secret", "privGet"} {
			if _, ok := items[hidden]; ok {
				t.Errorf("private member %q leaked into another package's completion: %v", hidden, completionNames(items))
			}
		}
	})
	t.Run("same package", func(t *testing.T) {
		src := lib + "\nfn localUse() -> Int {\n    let item = make()\n    item.\n    0\n}\n"
		root := writeModule(t, map[string]string{
			"mod.kg":     validManifestText(),
			"lib/lib.kg": src,
		})
		s, ctx, _ := startServer(t, root, 0)
		doc := uri.File(filepath.Join(root, "lib", "lib.kg"))
		openDoc(s, ctx, doc, 1, src)
		items := completeAt(t, s, ctx, doc, pos(t, src, "item.", 0, 5))
		for _, want := range []string{"name", "secret", "pubGet", "privGet"} {
			if _, ok := items[want]; !ok {
				t.Errorf("same-package member %q missing: %v", want, completionNames(items))
			}
		}
	})
}

func TestHoverPackageQualifiedRecordType(t *testing.T) {
	lib := "pub type Item = {\n    pub value Int\n}\n\npub fn Item.create() -> Item {\n    Item { value: 1 }\n}\n"
	mainSrc := "import lib from app/lib\n\nfn use() -> Int {\n    lib.Item.create().value\n}\n"
	root := writeModule(t, map[string]string{
		"mod.kg":       validManifestText(),
		"lib/lib.kg":   lib,
		"main/main.kg": mainSrc,
	})
	s, ctx, _ := startServer(t, root, 0)
	doc := uri.File(filepath.Join(root, "main", "main.kg"))
	openDoc(s, ctx, doc, 1, mainSrc)
	h, err := s.Hover(ctx, &protocol.HoverParams{TextDocumentPositionParams: at(doc, pos(t, mainSrc, "lib.Item", 0, 4))})
	if err != nil || h == nil {
		t.Fatalf("hover: %v %+v", err, h)
	}
	got := h.Contents.(*protocol.MarkupContent).Value
	if !strings.Contains(got, "pub type Item") || strings.Contains(got, "package-private") || strings.Contains(got, "Item.value:") {
		t.Fatalf("qualified record hover = %q", got)
	}
}

func TestWatchedClosedManifestDiagnosticsRepair(t *testing.T) {
	root := writeModule(t, map[string]string{
		"mod.kg":       validManifestText(),
		"main/main.kg": "fn main() -> Void {}\n",
	})
	s, ctx, c := startServer(t, root, 0)
	mainURI := uri.File(filepath.Join(root, "main", "main.kg"))
	mainSrc := "fn main() -> Void {}\n"
	openDoc(s, ctx, mainURI, 1, mainSrc)
	modPath := filepath.Join(root, "mod.kg")
	modURI := uri.File(modPath)
	notify := func() {
		t.Helper()
		if err := s.DidChangeWatchedFiles(ctx, &protocol.DidChangeWatchedFilesParams{Changes: []protocol.FileEvent{{URI: modURI, Type: protocol.FileChangeTypeChanged}}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(modPath, []byte("Module { name: 123 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	notify()
	if p := lastPub(c, modURI); p == nil || len(p.Diagnostics) == 0 {
		t.Fatalf("watched invalid manifest published no diagnostics: %+v", p)
	}
	if p := lastPub(c, mainURI); p == nil || len(p.Diagnostics) == 0 {
		t.Fatalf("open source did not receive the load failure: %+v", p)
	}
	if err := os.WriteFile(modPath, []byte(validManifestText()), 0o644); err != nil {
		t.Fatal(err)
	}
	notify()
	if p := lastPub(c, modURI); p == nil || len(p.Diagnostics) != 0 {
		t.Fatalf("watched manifest repair did not clear diagnostics: %+v", p)
	}
	if p := lastPub(c, mainURI); p == nil || len(p.Diagnostics) != 0 {
		t.Fatalf("source diagnostics did not clear after manifest repair: %+v", p)
	}
}

func TestBuildFileDefinitionAndReferences(t *testing.T) {
	buildSrc := "import build from std/build\n\nfn chosen() -> String {\n    \"app\"\n}\n\nfn configure(b: build.Builder) -> Void! {\n    let app = b.executable(chosen(), \"\", b.request().target())?\n}\n"
	root := writeModule(t, map[string]string{
		"mod.kg":       validManifestText(),
		"main/main.kg": "fn main() -> Void {}\n",
		"build.kg":     buildSrc,
	})
	s, ctx, _ := startServer(t, root, 0)
	buildURI := uri.File(filepath.Join(root, "build.kg"))
	openDoc(s, ctx, buildURI, 1, buildSrc)
	callPos := pos(t, buildSrc, "chosen()", 1, 2)
	def, err := s.Definition(ctx, &protocol.DefinitionParams{TextDocumentPositionParams: at(buildURI, callPos)})
	if err != nil {
		t.Fatal(err)
	}
	loc, ok := def.(*protocol.Location)
	if !ok || loc == nil || loc.URI != buildURI || loc.Range.Start.Line != 2 {
		t.Fatalf("build.kg definition: %v %#v", err, def)
	}
	refs, err := s.References(ctx, &protocol.ReferenceParams{TextDocumentPositionParams: at(buildURI, callPos), Context: protocol.ReferenceContext{IncludeDeclaration: true}})
	if err != nil {
		t.Fatal(err)
	}
	lines := map[uint32]int{}
	for _, r := range refs {
		if r.URI != buildURI {
			t.Fatalf("reference outside build.kg: %+v", r)
		}
		lines[r.Range.Start.Line]++
	}
	if len(refs) != 2 || lines[2] != 1 || lines[7] != 1 {
		t.Fatalf("build.kg references = %+v", refs)
	}
}

func TestWorkspaceSymbolsDedupDependencyPackages(t *testing.T) {
	root := writeModule(t, map[string]string{
		"lib/mod.kg":       "Module {\n    name: \"lib\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n",
		"lib/lib.kg":       "pub fn uniqueMarker() -> Int {\n    1\n}\n",
		"app/mod.kg":       "Module {\n    name: \"app\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\nRequire { name: \"lib\", version: \"v0.1.0\" }\n",
		"app/mod.local.kg": "Replace { name: \"lib\", path: \"../lib\" }\n",
		"app/main.kg":      "import {uniqueMarker} from lib\nprint(\"${uniqueMarker()}\")\n",
	})
	s, ctx, _ := startServer(t, root, 0)
	syms, err := s.Symbols(ctx, &protocol.WorkspaceSymbolParams{Query: "uniqueMarker"})
	if err != nil {
		t.Fatal(err)
	}
	list := syms.(protocol.SymbolInformationSlice)
	if len(list) != 1 || list[0].Name != "uniqueMarker" {
		t.Fatalf("workspace symbols = %+v", list)
	}
}

func TestTypeDefinitionUsesInstantiatedFieldType(t *testing.T) {
	src := "type Item = {\n    pub n Int\n}\n\ntype Holder[T] = {\n    pub value T\n}\n\ntype Concrete = {\n    pub value Item\n}\n\nlet generic = Holder[Item] { value: Item { n: 7 } }\nlet concrete = Concrete { value: Item { n: 9 } }\nlet actual = generic.value\nprint(\"${generic.value.n}/${concrete.value.n}/${actual.n}\")\n"
	s, ctx, doc, _ := openScript(t, src)
	for _, needle := range []string{"generic.value", "concrete.value"} {
		res, err := s.TypeDefinition(ctx, &protocol.TypeDefinitionParams{TextDocumentPositionParams: at(doc, pos(t, src, needle, 0, strings.Index(needle, ".")+1))})
		if err != nil {
			t.Fatal(err)
		}
		loc, ok := res.(*protocol.Location)
		if !ok || loc == nil || loc.URI != doc || loc.Range.Start.Line != 0 || loc.Range.Start.Character != 5 {
			t.Fatalf("type definition for %s = %v %#v", needle, err, res)
		}
	}
}

func TestDocumentSymbolFlatForNonHierarchicalClient(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.kg")
	src := "fn parent() -> Int {\n    1\n}\n\ntype Box = {\n    pub field Int\n}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := uri.File(path)
	init := func(hierarchical bool) *Server {
		std, _ := filepath.Abs("../../../std")
		s := newServer(std)
		p := &protocol.InitializeParams{}
		p.WorkspaceFolders = protocol.NewNullable([]protocol.WorkspaceFolder{{URI: uri.File(root), Name: "root"}})
		p.Capabilities.TextDocument = &protocol.TextDocumentClientCapabilities{
			DocumentSymbol: &protocol.DocumentSymbolClientCapabilities{HierarchicalDocumentSymbolSupport: &hierarchical},
		}
		ctx := protocol.WithClient(context.Background(), &memClient{})
		if _, err := s.Initialize(ctx, p); err != nil {
			t.Fatal(err)
		}
		return s
	}
	open := func(s *Server) context.Context {
		ctx := protocol.WithClient(context.Background(), &memClient{})
		openDoc(s, ctx, doc, 1, src)
		return ctx
	}
	flatServer := init(false)
	flat, err := flatServer.DocumentSymbol(open(flatServer), &protocol.DocumentSymbolParams{TextDocument: protocol.TextDocumentIdentifier{URI: doc}})
	if err != nil {
		t.Fatal(err)
	}
	list, ok := flat.(protocol.SymbolInformationSlice)
	if !ok {
		t.Fatalf("non-hierarchical client got %T", flat)
	}
	byName := map[string]protocol.SymbolInformation{}
	for _, sym := range list {
		if sym.Location.URI != doc {
			t.Errorf("symbol %s location URI = %s", sym.Name, sym.Location.URI)
		}
		byName[sym.Name] = sym
	}
	if _, ok := byName["parent"]; !ok {
		t.Fatalf("flat symbols missing parent: %+v", list)
	}
	field, ok := byName["field"]
	if !ok || field.ContainerName == nil || *field.ContainerName != "Box" {
		t.Fatalf("flat child symbol = %+v", byName["field"])
	}
	hierServer := init(true)
	hier, err := hierServer.DocumentSymbol(open(hierServer), &protocol.DocumentSymbolParams{TextDocument: protocol.TextDocumentIdentifier{URI: doc}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := hier.(protocol.DocumentSymbolSlice); !ok {
		t.Fatalf("hierarchical client got %T", hier)
	}
}

func TestFoldingRangeCRLFMatchesLF(t *testing.T) {
	lf := "fn twice(n: Int) -> Int {\n    n + n\n}\n"
	for _, tc := range []struct{ name, src string }{
		{"lf", lf},
		{"crlf", strings.ReplaceAll(lf, "\n", "\r\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "main.kg")
			if err := os.WriteFile(path, []byte(tc.src), 0o644); err != nil {
				t.Fatal(err)
			}
			s, ctx, _ := startServer(t, root, 0)
			s.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri.File(path), Version: 1, Text: tc.src}})
			folds, err := s.FoldingRanges(ctx, &protocol.FoldingRangeParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(path)}})
			if err != nil || len(folds) == 0 || folds[0].StartLine != 0 || folds[0].EndLine != 2 {
				t.Fatalf("folding ranges = %v %+v", err, folds)
			}
		})
	}
}

func TestSemanticTokensLocalVariablesAndShadowing(t *testing.T) {
	src := "fn outer(x: Int) -> Int {\n    let total = x + 1\n    if true {\n        let x = total + 1\n        x\n    } else {\n        total\n    }\n}\n"
	root := t.TempDir()
	path := filepath.Join(root, "main.kg")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	s, ctx, _ := startServer(t, root, 0)
	doc := uri.File(path)
	openDoc(s, ctx, doc, 1, src)
	toks, err := s.SemanticTokensFull(ctx, &protocol.SemanticTokensParams{TextDocument: protocol.TextDocumentIdentifier{URI: doc}})
	if err != nil || toks == nil {
		t.Fatalf("semantic tokens: %v %+v", err, toks)
	}
	rows := decodeSemanticRows(toks.Data)
	atPos := func(p protocol.Position) []uint32 {
		for _, r := range rows {
			if r[0] == p.Line && r[1] == p.Character {
				return r[:]
			}
		}
		return nil
	}
	const (
		typVariable = 5
		typParam    = 4
		modDecl     = 1
	)
	for _, tc := range []struct {
		name     string
		needle   string
		nth      int
		offset   int
		length   uint32
		declared bool
	}{
		{"total decl", "total =", 0, 0, 5, true},
		{"total use", "total + 1", 0, 0, 5, false},
		{"inner x decl", "let x =", 0, 4, 1, true},
		{"inner x use", "        x\n    } else", 0, 8, 1, false},
		{"last total", "        total\n", 0, 8, 5, false},
	} {
		p := pos(t, src, tc.needle, tc.nth, tc.offset)
		r := atPos(p)
		if r == nil {
			t.Errorf("%s: no semantic token at %+v in %v", tc.name, p, rows)
			continue
		}
		if r[2] != tc.length || r[3] != typVariable {
			t.Errorf("%s token = %v, want length %d type %d", tc.name, r, tc.length, typVariable)
		}
		if got := r[4]&modDecl != 0; got != tc.declared {
			t.Errorf("%s declaration modifier = %v, want %v (token %v)", tc.name, got, tc.declared, r)
		}
	}
	for _, p := range []protocol.Position{pos(t, src, "x: Int", 0, 0), pos(t, src, "x + 1", 0, 0)} {
		r := atPos(p)
		if r == nil || r[3] != typParam {
			t.Errorf("parameter token at %+v = %v, want type %d", p, r, typParam)
		}
	}
}
