package schema

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"kigumi/internal/toolchain/version"
)

// Diagnostic is one machine-readable problem an emitter reports instead of
// silently dropping a declaration: Code is stable for a consumer to switch
// on, Message is for a human, and Source is the declaration's stable ID.
type Diagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Source   string `json:"source,omitempty"`
}

// C-header diagnostic codes; a consumer matches these exact strings.
const (
	DiagCHeaderUnsupportedType = "header-unsupported-type"
	DiagCHeaderUnsupportedDecl = "header-unsupported-declaration"
	DiagCHeaderNotCABI         = "header-not-c-abi"
	DiagCHeaderDuplicateName   = "header-duplicate-name"
	DiagCHeaderCycle           = "header-cycle"
	DiagCHeaderEmptyRecord     = "header-empty-record"
	DiagCHeaderReservedName    = "header-reserved-name"
	DiagCHeaderVariadicAlone   = "header-variadic-alone"
)

// CHeaderOptions configures EmitCHeader.
type CHeaderOptions struct {
	// Guard is the include guard macro; derived from the module's first scope
	// package when empty.
	Guard string
}

// CHeaderDecl records one declaration the header emitted, in header order.
type CHeaderDecl struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Symbol string `json:"symbol"`
}

// CHeader is a rendered C header plus what it emitted and what it left out;
// byte-identical input renders byte-identical output.
type CHeader struct {
	Guard        string        `json:"guard"`
	Text         string        `json:"text"`
	Declarations []CHeaderDecl `json:"declarations"`
	Diagnostics  []Diagnostic  `json:"diagnostics"`
}

// EmitCHeader renders the C declarations of mod's ABI boundary: opaque
// extern types, layout(C) records and extern/export(C) functions. A
// declaration with no C representation is reported in Diagnostics and left
// out, the way a C-header importer lists what it skipped.
func EmitCHeader(mod *Module, opt CHeaderOptions) CHeader {
	w := &headerWriter{byID: map[string]*Declaration{}, bad: map[string]bool{}}
	for _, d := range mod.Declarations {
		w.byID[d.ID] = d
	}
	guard := opt.Guard
	if guard == "" {
		guard = defaultGuard(mod)
	} else {
		guard = safeCIdentifier(guard)
	}

	var opaques, records, fns, statics []*Declaration
	for _, d := range mod.Declarations {
		switch {
		case d.Kind == KindType && d.Opaque:
			opaques = append(opaques, d)
		case d.Kind == KindType && d.Layout != "":
			records = append(records, d)
		case d.Kind == KindFn && d.ABI != nil:
			fns = append(fns, d)
		case d.Kind == KindStatic && d.ABI != nil:
			statics = append(statics, d)
		case d.ABI != nil:
			w.report(DiagCHeaderUnsupportedDecl, d, "a %s declaration cannot cross the C ABI", d.Kind)
		}
	}

	sort.SliceStable(opaques, func(i, j int) bool { return opaques[i].Name < opaques[j].Name })
	sort.SliceStable(fns, func(i, j int) bool {
		if si, sj := w.symbolOf(fns[i]), w.symbolOf(fns[j]); si != sj {
			return si < sj
		}
		return fns[i].ID < fns[j].ID
	})
	sort.SliceStable(statics, func(i, j int) bool {
		if si, sj := w.symbolOf(statics[i]), w.symbolOf(statics[j]); si != sj {
			return si < sj
		}
		return statics[i].ID < statics[j].ID
	})

	ordered := w.orderRecords(records)

	var decls []CHeaderDecl
	var body []string
	seenType := map[string]bool{}
	emittedType := map[string]bool{}
	for _, d := range opaques {
		if !w.claimName(seenType, d) {
			continue
		}
		body = append(body, w.opaqueText(d))
		decls = append(decls, CHeaderDecl{ID: d.ID, Kind: "opaque", Symbol: d.Name})
		emittedType[d.Name] = true
	}
	claimed := make([]*Declaration, 0, len(ordered))
	claimedIDs := map[string]bool{}
	for _, d := range ordered {
		if !w.claimName(seenType, d) {
			continue
		}
		claimed = append(claimed, d)
		claimedIDs[d.ID] = true
	}
	w.markBadRecords(claimed)
	for _, d := range ordered {
		if !claimedIDs[d.ID] {
			continue
		}
		if w.bad[d.ID] {
			// Report this record's own first field failure without letting
			// its precomputed bad mark reject a self-pointer field.
			delete(w.bad, d.ID)
			_, _ = w.structText(d)
			w.bad[d.ID] = true
			continue
		}
		text, ok := w.structText(d)
		if !ok {
			continue
		}
		body = append(body, text)
		decls = append(decls, CHeaderDecl{ID: d.ID, Kind: "struct", Symbol: d.Name})
		emittedType[d.Name] = true
	}
	type seenC struct {
		kind, key string
	}
	seenSymbol := map[string]seenC{}
	for _, d := range statics {
		text, symbol, ok := w.staticText(d)
		if !ok {
			continue
		}
		if emittedType[symbol] {
			w.report(DiagCHeaderDuplicateName, d, "the C symbol `%s` is already declared by a C type", symbol)
			continue
		}
		key, ok := w.staticCompatKey(d)
		if !ok {
			w.report(DiagCHeaderUnsupportedType, d, "static `%s` has no C representation", d.Name)
			continue
		}
		if prev, dup := seenSymbol[symbol]; dup {
			if prev.kind != "static" || prev.key != key {
				w.report(DiagCHeaderDuplicateName, d, "the C symbol `%s` is already declared by another declaration", symbol)
			}
			continue
		}
		seenSymbol[symbol] = seenC{kind: "static", key: key}
		body = append(body, text)
		decls = append(decls, CHeaderDecl{ID: d.ID, Kind: "static", Symbol: symbol})
	}
	for _, d := range fns {
		text, symbol, ok := w.fnText(d)
		if !ok {
			continue
		}
		if emittedType[symbol] {
			w.report(DiagCHeaderDuplicateName, d, "the C symbol `%s` is already declared by a C type", symbol)
			continue
		}
		key, ok := w.fnCompatKey(d)
		if !ok {
			w.report(DiagCHeaderUnsupportedType, d, "function `%s` has a type with no C representation", d.Name)
			continue
		}
		if prev, dup := seenSymbol[symbol]; dup {
			if prev.kind != "fn" || prev.key != key {
				w.report(DiagCHeaderDuplicateName, d, "the C symbol `%s` is already declared by another prototype", symbol)
			}
			continue
		}
		seenSymbol[symbol] = seenC{kind: "fn", key: key}
		body = append(body, text)
		decls = append(decls, CHeaderDecl{ID: d.ID, Kind: "fn", Symbol: symbol})
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "/* Generated by `kigumi emit-c-header`; do not edit.\n * schema-version: %s\n * canonical-abi-version: %s\n */\n",
		schemaVersion(mod.Envelope), version.CanonicalABIVersion)
	fmt.Fprintf(&sb, "#ifndef %s\n#define %s\n", guard, guard)
	includes := w.includes()
	if len(includes) != 0 {
		sb.WriteString("\n")
		for _, inc := range includes {
			fmt.Fprintf(&sb, "#include <%s>\n", inc)
		}
	}
	sb.WriteString("\n#ifdef __cplusplus\nextern \"C\" {\n#endif\n")
	for _, text := range body {
		sb.WriteString("\n")
		sb.WriteString(text)
		sb.WriteString("\n")
	}
	sb.WriteString("\n#ifdef __cplusplus\n}\n#endif\n")
	fmt.Fprintf(&sb, "\n#endif /* %s */\n", guard)

	for _, d := range w.diags {
		sb.WriteString("\n/* ")
		sb.WriteString(d.Severity)
		sb.WriteString("[")
		sb.WriteString(d.Code)
		sb.WriteString("]: ")
		sb.WriteString(safeCComment(d.Message))
		if d.Source != "" {
			sb.WriteString(" (")
			sb.WriteString(safeCComment(d.Source))
			sb.WriteString(")")
		}
		sb.WriteString(" */")
	}
	return CHeader{Guard: guard, Text: sb.String(), Declarations: decls, Diagnostics: w.diags}
}

type headerWriter struct {
	byID map[string]*Declaration
	// bad marks a declaration whose C name cannot be emitted (not an
	// identifier, a reserved word, or a duplicate), so a reference to it
	// fails instead of leaking an invalid C tag.
	bad   map[string]bool
	diags []Diagnostic
	// usedBool/usedInt/usedSize track which headers the emitted declarations need.
	usedBool, usedInt, usedSize bool
}

func (w *headerWriter) report(code string, d *Declaration, format string, args ...any) {
	w.diags = append(w.diags, Diagnostic{Code: code, Severity: "warning", Message: fmt.Sprintf(format, args...), Source: d.ID})
}

// markBadRecords marks every claimed record that cannot emit, including those
// that reference another bad record through a pointer, before emission order
// can affect the result.
func (w *headerWriter) markBadRecords(records []*Declaration) {
	for _, d := range records {
		if len(d.Fields) == 0 {
			w.bad[d.ID] = true
		}
	}
	usedBool, usedInt, usedSize := w.usedBool, w.usedInt, w.usedSize
	defer func() {
		w.usedBool, w.usedInt, w.usedSize = usedBool, usedInt, usedSize
	}()
	for changed := true; changed; {
		changed = false
		for _, d := range records {
			if w.bad[d.ID] {
				continue
			}
			for _, f := range d.Fields {
				if _, ok := w.declType(f.Type, "f", 0); !ok {
					w.bad[d.ID] = true
					changed = true
					break
				}
			}
		}
	}
}

func (w *headerWriter) includes() []string {
	var out []string
	if w.usedBool {
		out = append(out, "stdbool.h")
	}
	if w.usedSize {
		out = append(out, "stddef.h")
	}
	if w.usedInt {
		out = append(out, "stdint.h")
	}
	return out
}

func (w *headerWriter) symbolOf(d *Declaration) string {
	if d.ABI != nil && d.ABI.Symbol != "" {
		return d.ABI.Symbol
	}
	return d.Name
}

// claimName reserves a C type name for d, reporting a second declaration that
// wants the same one rather than emitting two conflicting structs.
func (w *headerWriter) claimName(seen map[string]bool, d *Declaration) bool {
	if !isCIdent(d.Name) {
		w.report(DiagCHeaderDuplicateName, d, "`%s` is not a C identifier", d.Name)
		w.bad[d.ID] = true
		return false
	}
	if cKeyword(d.Name) {
		w.report(DiagCHeaderReservedName, d, "`%s` is a reserved word in C or C++ and cannot name a C type", d.Name)
		w.bad[d.ID] = true
		return false
	}
	if seen[d.Name] {
		w.report(DiagCHeaderDuplicateName, d, "the C type name `%s` is already declared by another type", d.Name)
		w.bad[d.ID] = true
		return false
	}
	seen[d.Name] = true
	return true
}

func (w *headerWriter) opaqueText(d *Declaration) string {
	return fmt.Sprintf("/* %s */\ntypedef struct %s %s;", originComment(d), d.Name, d.Name)
}

func (w *headerWriter) structText(d *Declaration) (string, bool) {
	if len(d.Fields) == 0 {
		w.report(DiagCHeaderEmptyRecord, d, "an empty layout(C) record has no C representation (C has no zero-size struct)")
		w.bad[d.ID] = true
		return "", false
	}
	names := sanitizedNames(d.Fields, "f")
	var fields []string
	for i, f := range d.Fields {
		text, ok := w.declType(f.Type, names[i], 0)
		if !ok {
			w.report(DiagCHeaderUnsupportedType, d, "field `%s` has type `%s`, which has no C representation", f.Name, displayOf(f.Type))
			w.bad[d.ID] = true
			return "", false
		}
		fields = append(fields, "    "+text+";")
	}
	var attrs []string
	if d.Layout == "packed" {
		attrs = append(attrs, "packed")
	}
	if d.Align > 0 {
		attrs = append(attrs, fmt.Sprintf("aligned(%d)", d.Align))
	}
	attr := ""
	if len(attrs) != 0 {
		attr = " __attribute__((" + strings.Join(attrs, ", ") + "))"
	}
	return fmt.Sprintf("/* %s */\nstruct %s {\n%s\n}%s;\ntypedef struct %s %s;",
		originComment(d), d.Name, strings.Join(fields, "\n"), attr, d.Name, d.Name), true
}

func (w *headerWriter) fnText(d *Declaration) (string, string, bool) {
	if d.ABI.Name != "C" {
		w.report(DiagCHeaderNotCABI, d, "`%s(%s)` has no C declaration", d.ABI.Block, d.ABI.Name)
		return "", "", false
	}
	symbol := w.symbolOf(d)
	if !isCIdent(symbol) {
		w.report(DiagCHeaderDuplicateName, d, "`%s` is not a C identifier", symbol)
		return "", "", false
	}
	if cKeyword(symbol) {
		w.report(DiagCHeaderReservedName, d, "`%s` is a reserved word in C or C++ and cannot name a C function", symbol)
		return "", "", false
	}
	if d.ABI.Variadic && len(d.Params) == 0 {
		w.report(DiagCHeaderVariadicAlone, d, "`%s` is variadic with no named parameter, which C cannot declare", d.Name)
		return "", "", false
	}
	names := sanitizedNames(d.Params, "arg")
	var params []string
	for i, p := range d.Params {
		text, ok := w.declType(p.Type, names[i], 0)
		if !ok {
			w.report(DiagCHeaderUnsupportedType, d, "parameter `%s` has type `%s`, which has no C representation", p.Name, displayOf(p.Type))
			return "", "", false
		}
		params = append(params, text)
	}
	if d.ABI.Variadic {
		params = append(params, "...")
	}
	list := "(void)"
	if len(params) != 0 {
		list = "(" + strings.Join(params, ", ") + ")"
	}
	sig, ok := w.fnSignature(d.Return, symbol, list, 0)
	if !ok {
		w.report(DiagCHeaderUnsupportedType, d, "the return type `%s` has no C representation", displayOf(d.Return))
		return "", "", false
	}
	return fmt.Sprintf("/* %s */\n%s;", originComment(d), sig), symbol, true
}

// fnCompatKey renders the C signature with fixed names so compatible repeated
// declarations compare equal regardless of parameter names or origin comments.
func (w *headerWriter) fnCompatKey(d *Declaration) (string, bool) {
	var params []string
	for i, p := range d.Params {
		text, ok := w.declType(p.Type, "arg"+strconv.Itoa(i), 0)
		if !ok {
			return "", false
		}
		params = append(params, text)
	}
	if d.ABI.Variadic {
		params = append(params, "...")
	}
	list := "(void)"
	if len(params) != 0 {
		list = "(" + strings.Join(params, ", ") + ")"
	}
	return w.fnSignature(d.Return, "f", list, 0)
}

func (w *headerWriter) staticCompatKey(d *Declaration) (string, bool) {
	return w.declType(d.StaticType, "x", 0)
}

// staticText renders an extern/export(C) static as the C object declaration
// `extern int32_t counter;`, the type the backends give the global.
func (w *headerWriter) staticText(d *Declaration) (string, string, bool) {
	if d.ABI.Name != "C" {
		w.report(DiagCHeaderNotCABI, d, "`%s(%s)` has no C declaration", d.ABI.Block, d.ABI.Name)
		return "", "", false
	}
	symbol := w.symbolOf(d)
	if !isCIdent(symbol) {
		w.report(DiagCHeaderDuplicateName, d, "`%s` is not a C identifier", symbol)
		return "", "", false
	}
	if cKeyword(symbol) {
		w.report(DiagCHeaderReservedName, d, "`%s` is a reserved word in C or C++ and cannot name a C static", symbol)
		return "", "", false
	}
	if d.StaticType == nil {
		w.report(DiagCHeaderUnsupportedType, d, "static `%s` has no declared type", d.Name)
		return "", "", false
	}
	text, ok := w.declType(d.StaticType, symbol, 0)
	if !ok {
		w.report(DiagCHeaderUnsupportedType, d, "static `%s` has type `%s`, which has no C representation", d.Name, displayOf(d.StaticType))
		return "", "", false
	}
	return fmt.Sprintf("/* %s */\nextern %s;", originComment(d), text), symbol, true
}

// declaratorPlaceholder marks where a function declarator's name belongs while
// declType spells a pointer-shaped return type.
const declaratorPlaceholder = "\x00"

// fnSignature renders a function's `ret name(params)` declaration. A return
// type that is a pointer to an array or to a function must move the parameter
// list into its parenthesized declarator — `const uint8_t (*make(void))[4]` or
// `int32_t (*handler(void))(const uint8_t *)` — so declType spells the return
// and the placeholder is replaced with the function's own declarator.
func (w *headerWriter) fnSignature(ret *TypeRef, name, list string, depth int) (string, bool) {
	if ret == nil {
		return "void " + name + list, true
	}
	if w.declaratorReturn(w.resolve(ret, depth), depth) {
		text, ok := w.declType(ret, declaratorPlaceholder, depth)
		if !ok {
			return "", false
		}
		return strings.Replace(text, declaratorPlaceholder, name+list, 1), true
	}
	text, ok := w.typeName(ret, depth)
	if !ok {
		return "", false
	}
	return text + " " + name + list, true
}

// declaratorReturn reports a return type that C can only spell inside the
// function's own declarator: a function type or a pointer to a function or to
// a fixed array. Ordinary pointers keep typeName's `T *` spelling so existing
// headers stay byte-identical.
func (w *headerWriter) declaratorReturn(tr *TypeRef, depth int) bool {
	if tr == nil {
		return false
	}
	if tr.Kind == TRFn {
		return true
	}
	if tr.Kind != TRPointer || tr.Elem == nil {
		return false
	}
	elem := w.resolve(tr.Elem, depth)
	return elem != nil && (elem.Kind == TRFn || (elem.Kind == TRNamed && elem.WellKnown == WKFixedArray))
}

// orderRecords sorts records so a by-value field's struct is complete before
// the struct holding it, reporting a by-value cycle instead of emitting an
// uncompilable header.
func (w *headerWriter) orderRecords(records []*Declaration) []*Declaration {
	sorted := append([]*Declaration(nil), records...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	state := map[string]uint8{} // 1 visiting, 2 emitted, 3 failed
	var out []*Declaration
	var visit func(d *Declaration) bool
	visit = func(d *Declaration) bool {
		switch state[d.ID] {
		case 1:
			w.report(DiagCHeaderCycle, d, "`%s` is contained by value inside itself", d.Name)
			state[d.ID] = 3
			w.bad[d.ID] = true
			return false
		case 2:
			return true
		case 3:
			return false
		}
		state[d.ID] = 1
		for _, f := range d.Fields {
			dep, ok := w.valueRecord(f.Type, 0)
			if !ok || dep == nil {
				continue
			}
			if dep == d || !visit(dep) {
				if dep == d {
					w.report(DiagCHeaderCycle, d, "field `%s` makes `%s` contain itself by value", f.Name, d.Name)
				}
				state[d.ID] = 3
				w.bad[d.ID] = true
				return false
			}
		}
		state[d.ID] = 2
		out = append(out, d)
		return true
	}
	for _, d := range sorted {
		visit(d)
	}
	return out
}

// valueRecord resolves tr to the layout(C) record it carries by value, nil
// for anything else (a pointer, a scalar).
func (w *headerWriter) valueRecord(tr *TypeRef, depth int) (*Declaration, bool) {
	tr = w.resolve(tr, depth)
	if tr == nil {
		return nil, false
	}
	switch tr.Kind {
	case TRPrim, TRPointer, TRFn:
		return nil, tr.Kind != TRPrim || isCPrim(tr.Prim)
	case TRNamed:
		if tr.WellKnown == WKFixedArray && len(tr.Args) == 2 {
			return w.valueRecord(tr.Args[0], depth+1)
		}
		d := w.byID[declIDOf(tr)]
		if d == nil || d.Kind != KindType || d.Layout == "" {
			return nil, false
		}
		return d, true
	}
	return nil, false
}

// resolve follows a nominal defined type to its representation.
func (w *headerWriter) resolve(tr *TypeRef, depth int) *TypeRef {
	for depth < 32 && tr != nil && tr.Kind == TRNamed && tr.Decl != nil {
		d := w.byID[tr.Decl.ID]
		if d == nil || d.Form != "defined" || d.Underlying == nil {
			return tr
		}
		tr, depth = d.Underlying, depth+1
	}
	return tr
}

// opaqueStruct spells the C tag of an opaque extern type tr names, or ""
// when tr names anything else. A pointer to such a struct is representable
// even though the struct stays incomplete; the type is not representable by
// value.
func (w *headerWriter) opaqueStruct(tr *TypeRef) (string, bool) {
	if tr == nil || tr.Kind != TRNamed {
		return "", false
	}
	d := w.byID[declIDOf(tr)]
	if d == nil || d.Kind != KindType || !d.Opaque || d.Layout != "" || w.bad[d.ID] {
		return "", false
	}
	return "struct " + d.Name, true
}

// typeName renders a type as a C specifier, for a return type.
func (w *headerWriter) typeName(tr *TypeRef, depth int) (string, bool) {
	tr = w.resolve(tr, depth)
	if tr == nil {
		return "", false
	}
	switch tr.Kind {
	case TRPrim:
		return w.prim(tr.Prim)
	case TRPointer:
		if tr.Elem == nil {
			return "void *", true
		}
		elem := w.resolve(tr.Elem, depth)
		if elem != nil && elem.Kind == TRFn {
			return "", false
		}
		base, ok := w.opaqueStruct(elem)
		if !ok {
			base, ok = w.typeName(tr.Elem, depth)
			if !ok {
				return "", false
			}
		}
		if !tr.Mutable {
			if elem != nil && elem.Kind == TRPointer {
				// The pointee is the inner pointer itself: qualify that
				// pointer rather than the base type it points at.
				return base + "const *", true
			}
			if !strings.HasSuffix(base, "*") {
				base = "const " + base
			}
		}
		if strings.HasSuffix(base, "*") {
			return base + "*", true
		}
		return base + " *", true
	case TRNamed:
		d := w.byID[declIDOf(tr)]
		if d == nil || d.Kind != KindType || d.Layout == "" || w.bad[d.ID] {
			return "", false
		}
		return "struct " + d.Name, true
	}
	return "", false
}

// declType renders a C declaration of name with type tr: `int32_t x`,
// `const uint8_t *text`, `struct Point origin`, `uint8_t name[16]` or
// `int32_t (*fp)(void *)`.
func (w *headerWriter) declType(tr *TypeRef, name string, depth int) (string, bool) {
	if depth > 32 {
		return "", false
	}
	tr = w.resolve(tr, depth)
	if tr == nil {
		return "", false
	}
	switch tr.Kind {
	case TRPrim:
		base, ok := w.prim(tr.Prim)
		if !ok {
			return "", false
		}
		return base + " " + name, true
	case TRFn:
		// A bare `fn(...)` parameter or return is a C function pointer; a
		// return is spelled by fnSignature, which splices the outer list in.
		return w.fnPointer(tr, name, depth)
	case TRPointer:
		if tr.Elem == nil {
			return "void *" + name, true
		}
		elem := w.resolve(tr.Elem, depth)
		if elem != nil && elem.Kind == TRFn {
			ptr := "*" + name
			if !tr.Mutable {
				ptr = "const " + ptr
			}
			return w.fnPointer(elem, ptr, depth)
		}
		if base, ok := w.opaqueStruct(elem); ok {
			if tr.Mutable {
				return base + " *" + name, true
			}
			return "const " + base + " *" + name, true
		}
		ptr := "*" + name
		if elem != nil && elem.Kind == TRNamed && elem.WellKnown == WKFixedArray {
			ptr = "(" + ptr + ")"
		}
		if !tr.Mutable && elem != nil && elem.Kind == TRPointer {
			// The pointee is the inner pointer itself, so its qualifier
			// belongs directly before the outer `*`, not on the base type.
			ptr = "const " + ptr
		}
		inner, ok := w.declType(tr.Elem, ptr, depth+1)
		if !ok {
			return "", false
		}
		if !tr.Mutable && elem != nil && elem.Kind != TRPointer {
			inner = "const " + inner
		}
		return inner, true
	case TRNamed:
		if tr.WellKnown == WKFixedArray && len(tr.Args) == 2 {
			n := "0"
			if tr.Args[1] != nil && tr.Args[1].Value != "" {
				n = tr.Args[1].Value
			}
			if n == "0" {
				return "", false
			}
			return w.declType(tr.Args[0], name+"["+n+"]", depth+1)
		}
		d := w.byID[declIDOf(tr)]
		if d == nil || d.Kind != KindType || d.Layout == "" || w.bad[d.ID] {
			return "", false
		}
		return "struct " + d.Name + " " + name, true
	}
	return "", false
}

// fnPointer renders a C function pointer: `ret (*name)(params)`. A return
// type with its own declarator wraps the pointer declarator at the placeholder.
func (w *headerWriter) fnPointer(tr *TypeRef, name string, depth int) (string, bool) {
	if tr.Variadic && len(tr.Params) == 0 {
		return "", false
	}
	var params []string
	for i, p := range tr.Params {
		text, ok := w.declType(p, "arg"+strconv.Itoa(i), depth+1)
		if !ok {
			return "", false
		}
		params = append(params, text)
	}
	if tr.Variadic {
		params = append(params, "...")
	}
	list := "(void)"
	if len(params) != 0 {
		list = "(" + strings.Join(params, ", ") + ")"
	}
	if tr.Elem != nil && w.declaratorReturn(w.resolve(tr.Elem, depth+1), depth+1) {
		text, ok := w.declType(tr.Elem, declaratorPlaceholder, depth+1)
		if !ok {
			return "", false
		}
		return strings.Replace(text, declaratorPlaceholder, "(*"+name+")"+list, 1), true
	}
	ret := "void"
	if tr.Elem != nil {
		text, ok := w.typeName(tr.Elem, depth+1)
		if !ok {
			return "", false
		}
		ret = text
	}
	return fmt.Sprintf("%s (*%s)%s", ret, name, list), true
}

func (w *headerWriter) prim(name string) (string, bool) {
	switch name {
	case "Void", "Never":
		return "void", true
	case "Bool":
		w.usedBool = true
		return "bool", true
	case "Char":
		w.usedInt = true
		return "uint32_t", true
	case "usize":
		w.usedSize = true
		return "size_t", true
	case "isize":
		w.usedSize = true
		return "ptrdiff_t", true
	case "f32":
		return "float", true
	case "Float":
		return "double", true
	case "i8", "i16", "i32", "Int", "i128":
		w.usedInt = true
		if name == "i128" {
			return "__int128", true
		}
		return "int" + primWidth(name) + "_t", true
	case "u8", "u16", "u32", "u64", "u128":
		w.usedInt = true
		if name == "u128" {
			return "unsigned __int128", true
		}
		return "uint" + primWidth(name) + "_t", true
	}
	return "", false
}

func primWidth(name string) string {
	switch name {
	case "i8", "u8":
		return "8"
	case "i16", "u16":
		return "16"
	case "i32", "u32":
		return "32"
	}
	return "64"
}

func isCPrim(name string) bool {
	switch name {
	case "Void", "Never", "Bool", "Char", "usize", "isize", "f32", "Float",
		"i8", "i16", "i32", "Int", "i128", "u8", "u16", "u32", "u64", "u128":
		return true
	}
	return false
}

func declIDOf(tr *TypeRef) string {
	if tr == nil || tr.Decl == nil {
		return ""
	}
	return tr.Decl.ID
}

func displayOf(tr *TypeRef) string {
	if tr == nil {
		return "Void"
	}
	return tr.Display
}

func originComment(d *Declaration) string {
	kind := string(d.Kind)
	switch {
	case d.ABI != nil:
		kind = d.ABI.Block + "(" + d.ABI.Name + ")"
	case d.Kind == KindType && d.Opaque:
		kind = "opaque"
	case d.Kind == KindType && d.Layout != "":
		kind = "layout(" + d.Layout + ")"
	}
	return fmt.Sprintf("%s %s (%s:%d)", safeCComment(kind), safeCComment(d.ID), safeCComment(d.Origin.File), d.Origin.Line)
}

func safeCComment(s string) string {
	s = strings.ReplaceAll(s, "*/", "* /")
	return strings.ReplaceAll(s, "\n", " ")
}

func safeCIdentifier(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "KIGUMI_INCLUDE_GUARD"
	}
	if b.String()[0] >= '0' && b.String()[0] <= '9' {
		return "_" + b.String()
	}
	return b.String()
}

func defaultGuard(mod *Module) string {
	name := "KIGUMI"
	if len(mod.Envelope.Scope) != 0 && mod.Envelope.Scope[0] != "" {
		name = mod.Envelope.Scope[0]
	}
	var b strings.Builder
	b.WriteString("KIGUMI_")
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToUpper(r))
		} else {
			b.WriteByte('_')
		}
	}
	b.WriteString("_H")
	return b.String()
}

func sanitizedNames(members []*Member, prefix string) []string {
	names := make([]string, len(members))
	used := map[string]bool{}
	for i, m := range members {
		if isCIdent(m.Name) && !cKeyword(m.Name) {
			names[i] = m.Name
			used[m.Name] = true
		}
	}
	for i := range names {
		if names[i] != "" {
			continue
		}
		base := prefix + strconv.Itoa(i)
		name := base
		for n := 2; used[name]; n++ {
			name = base + "_" + strconv.Itoa(n)
		}
		used[name] = true
		names[i] = name
	}
	return names
}

func isCIdent(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		switch {
		case r == '_', unicode.IsLetter(r):
			continue
		case i > 0 && unicode.IsDigit(r):
			continue
		}
		return false
	}
	return true
}

func cKeyword(name string) bool {
	switch name {
	case "auto", "break", "case", "char", "const", "continue", "default", "do",
		"double", "else", "enum", "extern", "float", "for", "goto", "if",
		"inline", "int", "long", "register", "restrict", "return", "short",
		"signed", "sizeof", "static", "struct", "switch", "typedef", "union",
		"unsigned", "void", "volatile", "while", "_Bool", "_Alignas", "_Noreturn",
		"_Alignof", "_Atomic", "_Complex", "_Generic", "_Imaginary", "_Static_assert",
		"_Thread_local", "alignas", "alignof", "bool", "constexpr", "false",
		"nullptr", "static_assert", "thread_local", "true", "typeof", "typeof_unqual",
		"_BitInt", "_Decimal32", "_Decimal64", "_Decimal128",
		// C++17 and C++20 keywords, plus the alternative operator tokens;
		// the emitted header also has to parse when included from C++.
		"and", "and_eq", "asm", "bitand", "bitor", "catch", "char8_t",
		"char16_t", "char32_t", "class", "compl", "concept", "consteval",
		"constinit", "const_cast", "co_await", "co_return", "co_yield",
		"decltype", "delete", "dynamic_cast", "explicit", "export", "friend",
		"mutable", "namespace", "new", "noexcept", "not", "not_eq", "operator",
		"or", "or_eq", "private", "protected", "public", "reinterpret_cast",
		"requires", "static_cast", "template", "this", "throw", "try",
		"typeid", "typename", "using", "virtual", "wchar_t", "xor", "xor_eq":
		return true
	}
	return false
}
