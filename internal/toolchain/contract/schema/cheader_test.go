package schema_test

import (
	"strings"
	"testing"

	"kigumi/internal/toolchain/contract/schema"
)

const headerSrc = `
extern(C) {
    type Handle
    fn kg_test_open(path: *const u8, flags: i32, ...) -> i32
    fn shutdown(fd: i32) -> Void
}

pub type Point layout(C) = {
    pub x i32
    pub y i32
}

pub type Segment layout(C) = {
    pub from Point
    pub to Point
}

export(C) {
    fn origin() -> Point {
        Point { x: 0, y: 0 }
    }
}
`

// TestEmitCHeader renders the C boundary: opaque extern types, layout(C)
// records in dependency order, and extern/export(C) prototypes.
func TestEmitCHeader(t *testing.T) {
	m, res := loadModule(t, headerSrc)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{
		"#ifndef KIGUMI_MAIN_H",
		"#include <stdint.h>",
		"typedef struct Handle Handle;",
		"struct Point {\n    int32_t x;\n    int32_t y;\n};",
		"typedef struct Point Point;",
		"struct Segment {\n    struct Point from;\n    struct Point to;\n};",
		"int32_t kg_test_open(const uint8_t *path, int32_t flags, ...);",
		"void shutdown(int32_t fd);",
		"struct Point origin(void);",
	} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
	if strings.Index(h.Text, "struct Point {") > strings.Index(h.Text, "struct Segment {") {
		t.Errorf("a by-value field's struct must be complete before its holder:\n%s", h.Text)
	}
	if len(h.Declarations) != 6 {
		t.Errorf("emitted %d declarations, want 6: %+v", len(h.Declarations), h.Declarations)
	}
}

// TestEmitCHeaderStable pins determinism: the same checked module renders the
// same header, the property a build cache key depends on.
func TestEmitCHeaderStable(t *testing.T) {
	m, res := loadModule(t, headerSrc)
	mod, _ := schema.Build(m, res, schema.Options{})
	first := schema.EmitCHeader(mod, schema.CHeaderOptions{Guard: "API_H"})
	second := schema.EmitCHeader(mod, schema.CHeaderOptions{Guard: "API_H"})
	if first.Text != second.Text {
		t.Errorf("header is not stable across runs")
	}
	if !strings.Contains(first.Text, "#ifndef API_H") {
		t.Errorf("--guard was not used:\n%s", first.Text)
	}
}

// TestEmitCHeaderSkipsNonCDeclarations checks a declaration the header cannot
// express is reported, never silently dropped.
func TestEmitCHeaderSkipsNonCDeclarations(t *testing.T) {
	src := `
extern(C) {
    type Alias = i32
    fn kg_test_probe(path: *const u8) -> i32
}
`
	m, res := loadModule(t, src)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 1 || h.Diagnostics[0].Code != schema.DiagCHeaderUnsupportedDecl {
		t.Fatalf("want one unsupported-declaration diagnostic, got %+v", h.Diagnostics)
	}
	if h.Diagnostics[0].Source == "" {
		t.Errorf("a diagnostic must name the declaration it dropped")
	}
	if !strings.Contains(h.Text, "int32_t kg_test_probe(const uint8_t *path);") {
		t.Errorf("the supported declaration was dropped too:\n%s", h.Text)
	}
}

// TestEmitCHeaderABIBlockTypesOnlyWalked checks the IR sees declarations
// nested in an ABI block, which a top-level walk alone would miss.
func TestSchemaIRIncludesABIDeclarations(t *testing.T) {
	m, res := loadModule(t, headerSrc)
	mod, _ := schema.Build(m, res, schema.Options{})
	var open *schema.Declaration
	for _, d := range mod.Declarations {
		if d.Name == "kg_test_open" {
			open = d
		}
	}
	if open == nil {
		t.Fatalf("extern(C) fn is missing from the Schema IR")
	}
	if open.ABI == nil || open.ABI.Block != "extern" || open.ABI.Name != "C" || !open.ABI.Variadic {
		t.Errorf("open's ABI is %+v, want extern(C) variadic", open.ABI)
	}
	if open.Return == nil || open.Return.Prim != "i32" {
		t.Errorf("open's return type is %+v, want i32", open.Return)
	}
}

// TestEmitCHeaderOpaquePointers checks a pointer to an opaque extern type is
// representable: the C header a foreign library declares is `typedef struct
// H H; H *f(void);`, so the prototype and every record field holding that
// pointer must survive.
func TestEmitCHeaderOpaquePointers(t *testing.T) {
	m, res := loadModule(t, `
extern(C) {
    pub type Handle
    fn hdl_open(path: *const u8) -> *mut Handle
    fn hdl_close(h: *mut Handle) -> Void
    fn hdl_name(h: *const Handle) -> *const u8
}
pub type Ctx layout(C) = {
    pub h *mut Handle
    pub id i32
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{
		"typedef struct Handle Handle;",
		"struct Handle * hdl_open(const uint8_t *path);",
		"void hdl_close(struct Handle *h);",
		"const uint8_t * hdl_name(const struct Handle *h);",
		"struct Ctx {\n    struct Handle *h;\n    int32_t id;\n};",
		"typedef struct Ctx Ctx;",
	} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
}

// TestEmitCHeaderWideArrayBound pins a C array bound to the const generic's
// whole decimal value: a usize bound at 2^63 must not become negative.
func TestEmitCHeaderWideArrayBound(t *testing.T) {
	m, res := loadModule(t, `
extern(C) { fn fill(data: *mut [u8; 9223372036854775808]) }
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", h.Diagnostics)
	}
	if want := "void fill(uint8_t (*data)[9223372036854775808]);"; !strings.Contains(h.Text, want) {
		t.Errorf("missing %q in:\n%s", want, h.Text)
	}
}

func TestEmitCHeaderArrayPointers(t *testing.T) {
	m, res := loadModule(t, `pub type Buffers layout(C) = {
    pub data *mut [u8; 16]
    pub rows *const [[u8; 4]; 2]
}
extern(C) { fn fill(data: *mut [u8; 16]) }
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{"uint8_t (*data)[16];", "const uint8_t (*rows)[2][4];", "void fill(uint8_t (*data)[16]);"} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
}

func TestEmitCHeaderFunctionPointers(t *testing.T) {
	m, res := loadModule(t, `
extern(C) {
    fn qsort(base: *mut u8, nmemb: usize, size: usize, cmp: extern(C) fn(*const u8, *const u8) -> i32)
    fn signal(handler: extern(C) fn(i32) -> Void) -> extern(C) fn(i32) -> Void
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{
		"void qsort(uint8_t *base, size_t nmemb, size_t size, int32_t (*cmp)(const uint8_t *arg0, const uint8_t *arg1));",
		"void (*signal(void (*handler)(int32_t arg0)))(int32_t arg0);",
		"#include <stddef.h>",
	} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
}

func TestEmitCHeaderArrayPointerReturn(t *testing.T) {
	m, res := loadModule(t, `
extern(C) {
    fn get_id() -> *const [u8; 4]
    fn get_rows() -> *mut [[u8; 4]; 2]
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{
		"const uint8_t (*get_id(void))[4];",
		"uint8_t (*get_rows(void))[2][4];",
	} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
}

func TestEmitCHeaderStatics(t *testing.T) {
	m, res := loadModule(t, `
extern(C) {
    static errno: i32
}
export(C) {
    pub static mut counter: i32 = 0
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{"extern int32_t counter;", "extern int32_t errno;"} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
	var statics int
	for _, d := range h.Declarations {
		if d.Kind == "static" {
			statics++
		}
	}
	if statics != 2 {
		t.Errorf("emitted %d static declarations, want 2: %+v", statics, h.Declarations)
	}
}

func TestEmitCHeaderReservedWords(t *testing.T) {
	m, res := loadModule(t, `
extern(C) {
    type int layout(C) = { pub a i32 }
    fn union(a: i32)
    fn ok(a: i32)
}
export(C) {
    pub fn struct(a: i32) {}
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	var reserved int
	for _, d := range h.Diagnostics {
		if d.Code == schema.DiagCHeaderReservedName {
			reserved++
		}
	}
	if reserved != 3 {
		t.Fatalf("want 3 reserved-word diagnostics, got %+v", h.Diagnostics)
	}
	for _, bad := range []string{"struct int ", "typedef struct int int;", "void union(", "void struct("} {
		if strings.Contains(h.Text, bad) {
			t.Errorf("emitted invalid C %q in:\n%s", bad, h.Text)
		}
	}
	if !strings.Contains(h.Text, "void ok(int32_t a);") {
		t.Errorf("the valid declaration was dropped too:\n%s", h.Text)
	}
}

// TestEmitCHeaderVariadicWithoutNamedParameter pins that a C `...` with no
// preceding parameter is reported and dropped: C before C23 cannot spell an
// ellipsis-only prototype, so emitting `f(...)` would be invalid C.
func TestEmitCHeaderVariadicWithoutNamedParameter(t *testing.T) {
	m, res := loadModule(t, `
extern(C) {
    fn kg_log(...) -> Void
    fn kg_emit(fmt: *const u8, ...) -> i32
    fn kg_reg(cb: extern(C) fn(...) -> Void) -> Void
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	codes := map[string]int{}
	for _, d := range h.Diagnostics {
		codes[d.Code]++
	}
	if codes[schema.DiagCHeaderVariadicAlone] != 1 || codes[schema.DiagCHeaderUnsupportedType] != 1 {
		t.Fatalf("want one variadic-alone and one unsupported-type diagnostic, got %+v", h.Diagnostics)
	}
	for _, d := range h.Diagnostics {
		if d.Source == "" {
			t.Errorf("a diagnostic must name the declaration it dropped")
		}
	}
	for _, dropped := range []string{"kg_log(", "kg_reg("} {
		if strings.Contains(h.Text, dropped) {
			t.Errorf("emitted the unrepresentable %s prototype:\n%s", dropped, h.Text)
		}
	}
	if !strings.Contains(h.Text, "int32_t kg_emit(const uint8_t *fmt, ...);") {
		t.Errorf("the representable variadic prototype was dropped too:\n%s", h.Text)
	}
}

// TestEmitCHeaderPointerToPointerConst pins the inner qualifier of a
// pointer-to-pointer: `*const *const u8` is a pointer to a const pointer to
// const data, so the inner pointer keeps its own `const`.
func TestEmitCHeaderPointerToPointerConst(t *testing.T) {
	m, res := loadModule(t, `
extern(C) {
    fn touch(p: *const *const u8) -> Void
    fn touchmut(p: *mut *mut u8) -> Void
    fn touchmix(p: *const *mut u8) -> Void
    fn get() -> *const *const u8
}
pub type Cfg layout(C) = {
    pub data *const *const u8
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{
		"void touch(const uint8_t *const *p);",
		"void touchmut(uint8_t **p);",
		"void touchmix(uint8_t *const *p);",
		"const uint8_t *const * get(void);",
		"const uint8_t *const *data;",
	} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
}

// A Bool crosses the C boundary as `bool`, in a signature and in a record field, and pulls in stdbool.h.
func TestEmitCHeaderBool(t *testing.T) {
	m, res := loadModule(t, `
pub type Flags layout(C) = {
    pub ready Bool
    pub count i32
}

extern(C) {
    fn is_ready(f: Flags) -> Bool
}

export(C) {
    pub fn toggle(on: Bool) -> Bool {
        !on
    }
}
`)
	mod, _ := schema.Build(m, res, schema.Options{})
	h := schema.EmitCHeader(mod, schema.CHeaderOptions{})
	if len(h.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", h.Diagnostics)
	}
	for _, want := range []string{
		"#include <stdbool.h>",
		"struct Flags {\n    bool ready;\n    int32_t count;\n};",
		"bool is_ready(struct Flags f);",
		"bool toggle(bool on);",
	} {
		if !strings.Contains(h.Text, want) {
			t.Errorf("missing %q in:\n%s", want, h.Text)
		}
	}
}
