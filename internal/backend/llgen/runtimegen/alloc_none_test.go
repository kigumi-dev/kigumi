package runtimegen

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	opdef "kigumi/internal/compiler/mir/ops"
)

var (
	cFuncDef  = regexp.MustCompile(`(?m)^(?:static\s+|inline\s+)*[A-Za-z_][\w\s\*]*?\b([A-Za-z_]\w*)\s*\([^;{}]*\)\s*\{`)
	cCallName = regexp.MustCompile(`\b([A-Za-z_]\w*)\s*\(`)
)

// runtimeAllocators are what the C runtime allocates through: the libc family, its kg_ wrappers and the object allocator.
var runtimeAllocators = map[string]bool{
	"malloc": true, "calloc": true, "realloc": true, "strdup": true,
	"kg_malloc": true, "kg_calloc": true, "kg_realloc": true, "kg_malloc_n": true, "kg_calloc_n": true,
	"rt_int": true, "rt_float": true, "rt_char": true,
	"alloc": true, "alloc_in": true, "alloc_try": true, "alloc_in_try": true,
}

// callGraph maps each runtime function to the names it calls.
func callGraph(t *testing.T) map[string][]string {
	t.Helper()
	files, _ := filepath.Glob("runtime/*.inc")
	more, _ := filepath.Glob("runtime/*.[ch]")
	graph := map[string][]string{}
	for _, f := range append(files, more...) {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		for _, m := range cFuncDef.FindAllStringSubmatchIndex(text, -1) {
			name := text[m[2]:m[3]]
			end := strings.Index(text[m[1]:], "\n}\n")
			if end < 0 {
				end = len(text) - m[1]
			}
			for _, c := range cCallName.FindAllStringSubmatch(text[m[1]:m[1]+end], -1) {
				graph[name] = append(graph[name], c[1])
			}
		}
	}
	return graph
}

// runtimeBenign are runtime calls that never count: the failing path, releasing, boxing a payload-free result,
// and calling a callback (its own allocation is its own edge).
var runtimeBenign = map[string]bool{
	"rt_panic": true, "rt_panic_index": true, "task_fault": true,
	"rt_release": true, "rt_retain": true,
	"rt_bool": true, "rt_ptr": true, "rt_ordering": true,
	"rt_callv": true, "rt_callv_m": true, "rt_callv_lent": true,
}

// smallResultOps return only a flag or a byte through rt_int, which the small-int cache serves without allocating; any
// other scalar result boxes through the ambient allocator unless the backends lower the op inline.
var smallResultOps = map[string]bool{"SECRET_EQ_BYTES": true, "BLOCK_GET": true, "SECURE_ERASE": true}

func reachesAllocator(graph map[string][]string, name string, seen map[string]bool) string {
	if runtimeBenign[name] {
		return ""
	}
	if runtimeAllocators[name] {
		return name
	}
	if seen[name] {
		return ""
	}
	seen[name] = true
	for _, callee := range graph[name] {
		if hit := reachesAllocator(graph, callee, seen); hit != "" {
			return name + " -> " + hit
		}
	}
	return ""
}

// opCText maps an op name to the C text of its `@op` or `@arm` block.
func opCText() map[string]string {
	out := map[string]string{}
	var name string
	for _, line := range strings.Split(stdDispatchBodies, "\n") {
		if rest, ok := strings.CutPrefix(line, "@"); ok {
			word, arg, _ := strings.Cut(rest, " ")
			name = ""
			if word == "op" || word == "arm" {
				name = strings.TrimSpace(arg)
			}
			continue
		}
		if name != "" {
			out[name] += line + "\n"
		}
	}
	return out
}

// A fast first line; TestStdOpsHonourTheirAllocFact is the complete check.
// An `alloc none` op must not reach the runtime allocator from its C body unless the backends lower it inline (`direct`).
func TestAllocNoneOpsReachNoAllocator(t *testing.T) {
	graph := callGraph(t)
	bodies := opCText()
	checked := 0
	for _, op := range opdef.Registry.Ops {
		if op.Alloc != opdef.AllocNone {
			continue
		}
		body, ok := bodies[op.Name]
		if !ok {
			t.Errorf("op %s is marked alloc none but has no C body to scan", op.Name)
			continue
		}
		checked++
		if smallResultOps[op.Name] || (op.Direct != "" && directFallbackOps[op.Name] != "") {
			continue
		}
		for _, c := range cCallName.FindAllStringSubmatch(body, -1) {
			if chain := reachesAllocator(graph, c[1], map[string]bool{}); chain != "" {
				t.Errorf("op %s is marked alloc none, but its body reaches the allocator: %s", op.Name, chain)
				break
			}
		}
	}
	for name := range directFallbackOps {
		found := false
		for _, op := range opdef.Registry.Ops {
			found = found || op.Name == name && op.Direct != ""
		}
		if !found {
			t.Errorf("directFallbackOps lists %s, which is not an inline op", name)
		}
	}
	if checked < 10 {
		t.Fatalf("only %d alloc none ops were scanned", checked)
	}
}

// directFallbackOps are inline-lowered ops whose C body is reached only through a function value, which boxes its result
// and is charged by sem; the reason names why that body may box.
const fb = "boxes only as a function value or in a non-register shape, which sem charges"

var directFallbackOps = map[string]string{
	"LEN":                     fb,
	"ARRAY_LEN":               fb,
	"ARRAY_GET":               fb,
	"BYTES_GET":               fb,
	"ARGS_LEN":                fb,
	"MATH_SQRT":               fb,
	"MATH_FLOOR":              fb,
	"MATH_CEIL":               fb,
	"MATH_ROUND":              fb,
	"WRAPPING_ADD":            fb,
	"WRAPPING_SUB":            fb,
	"WRAPPING_MUL":            fb,
	"WRAPPING_SHL":            fb,
	"WRAPPING_SHR":            fb,
	"ROTATE_LEFT":             fb,
	"ROTATE_RIGHT":            fb,
	"CHAR_FROM_INT":           fb,
	"ARRAY_FIRST":             fb,
	"ARRAY_LAST":              fb,
	"MAP_SEED":                fb,
	"SECRET_BARRIER_U64":      fb,
	"SECRET_MASK_NONZERO_U64": fb,
	"SECRET_MASK_LT_U64":      fb,
	"SECRET_SELECT_U64":       fb,
	"MATH_TO_BITS":            fb,
	"MATH_FROM_BITS":          fb,
	"BLOCK_LEN":               fb,
	"BYTE_BUFFER_GET_U64":     fb,
	"U64_MUL_HIGH":            fb,
}
