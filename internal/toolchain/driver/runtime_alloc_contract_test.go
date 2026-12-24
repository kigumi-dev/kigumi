package driver_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	opdef "kigumi/internal/compiler/mir/ops"
)

// directOps are the `alloc none` ops the backends lower inline, so the C body is only their fallback; the probe skips them.
var directOps = map[string]string{
	"LEN": "scalar result, lowered inline", "ARRAY_LEN": "scalar result, lowered inline", "MAP_SEED": "scalar result, lowered inline",
	"MATH_SQRT": "scalar result, lowered inline", "MATH_FLOOR": "scalar result, lowered inline", "MATH_CEIL": "scalar result, lowered inline",
	"MATH_ROUND": "scalar result, lowered inline", "MATH_TO_BITS": "scalar result, lowered inline", "MATH_FROM_BITS": "scalar result, lowered inline",
	"WRAPPING_ADD": "scalar result, lowered inline", "WRAPPING_SUB": "scalar result, lowered inline", "WRAPPING_MUL": "scalar result, lowered inline",
	"WRAPPING_SHL": "scalar result, lowered inline", "WRAPPING_SHR": "scalar result, lowered inline", "ROTATE_LEFT": "scalar result, lowered inline",
	"ROTATE_RIGHT": "scalar result, lowered inline", "U64_MUL_HIGH": "scalar result, lowered inline",
	"SECRET_BARRIER_U64": "scalar result, lowered inline", "SECRET_MASK_NONZERO_U64": "scalar result, lowered inline",
	"SECRET_MASK_LT_U64": "scalar result, lowered inline", "SECRET_SELECT_U64": "scalar result, lowered inline",
	"BYTE_BUFFER_GET_U64": "scalar result, lowered inline", "BYTE_BUFFER_SET_U64": "scalar result, lowered inline",
	"ARRAY_GET": "Option result: sem charges the element copy and box per type", "ARRAY_FIRST": "Option result: sem charges the element copy and box per type",
	"ARRAY_LAST": "Option result: sem charges the element copy and box per type", "BYTES_GET": "Option of a scalar: sem charges the box per type",
	"CHAR_FROM_INT": "Option of a scalar: sem charges the box per type",
	"BLOCK_LEN":     "scalar result, lowered inline", "ARGS_LEN": "scalar result, lowered inline",
}

// probedOps are the ops rt_alloc_contract_test.c runs; an `alloc none` op must be one of them or be listed in directOps.
var probedOps = map[string]bool{
	"EQUALS": true, "COMPARE_TO": true, "SUBTLE_CT_EQ": true, "SECRET_EQ_BYTES": true, "SECURE_ERASE": true,
	"BOX_WITH": true, "BOX_WITH_MUT": true, "BOX_INTO": true, "UNINIT_INITIALIZE": true, "UNINIT_BORROW": true, "UNINIT_BORROW_MUT": true,
	"UNINIT_TAKE": true, "UNINIT_DROP": true, "BYTE_BUFFER_SET": true, "BYTE_BUFFER_COPY_FROM": true, "BYTE_BUFFER_FREEZE": true,
	"BYTE_BUFFER_FREEZE_STRING": true, "BLOCK_GET": true, "BLOCK_SET": true, "ALLOCATOR_SCOPE": true,
}

// TestStdOpsHonourTheirAllocFact runs every `alloc none` op, and the `explicit` one with an arena handed to it, once on large
// operands in a runtime built with allocation counters and the libc allocators wrapped, and demands zero allocations (for
// the explicit op: none through the ambient allocator).
func TestStdOpsHonourTheirAllocFact(t *testing.T) {
	for _, op := range opdef.Registry.Ops {
		switch {
		case op.Alloc == opdef.AllocNone && op.Direct != "":
			if directOps[op.Name] == "" {
				t.Errorf("op %s is alloc none and lowered inline, but has no reason in directOps", op.Name)
			}
		case op.Alloc == opdef.AllocNone || op.Alloc == opdef.AllocExplicit:
			if !probedOps[op.Name] {
				t.Errorf("op %s is marked %v but has no probe in rt_alloc_contract_test.c", op.Name, op.Alloc)
			}
		}
	}
	for name := range directOps {
		found := false
		for _, op := range opdef.Registry.Ops {
			found = found || op.Name == name && op.Alloc == opdef.AllocNone && op.Direct != ""
		}
		if !found {
			t.Errorf("directOps lists %s, which is no longer an inline alloc none op", name)
		}
	}
	requireZig(t)
	cc := testCompiler().CCompiler()
	rt, _ := filepath.Abs("../../backend/llgen/runtimegen/runtime")
	dir := t.TempDir()
	exe := filepath.Join(dir, "rt_alloc_contract")
	args := append(append([]string{}, cc[1:]...), "-I"+rt, "-g", "-O1", "-DKIGUMI_ALLOC_COUNT", "-DKIGUMI_CAP_HOST_ARGS", "-DKIGUMI_CAP_MEM_SECURE_ERASE",
		"-DKIGUMI_TASK_CATCH", "-DKIGUMI_FIXED_ARRAY", "-DKIGUMI_UNWIND", "-DKIGUMI_INT128",
		"-Wl,--wrap=malloc,--wrap=calloc,--wrap=realloc,--wrap=aligned_alloc,--wrap=posix_memalign,--wrap=strdup,--wrap=strndup,--wrap=mmap")
	args = append(args, strings.Fields(os.Getenv("KIGUMI_CFLAGS"))...)
	args = append(args, filepath.Join(rt, "tests", "rt_alloc_contract_test.c"), filepath.Join(rt, "rt_sys_weak.c"), buildZigFloatObject(t, dir), "-lm", "-o", exe)
	if out, err := exec.Command(cc[0], args...).CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", strings.Join(cc, " "), err, out)
	}
	out, err := exec.Command(exe).CombinedOutput()
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "PROBE" {
			seen[f[1]] = true
			if strings.HasSuffix(line, "BAD") {
				t.Errorf("an op breaks its alloc fact: %s", line)
			}
		}
	}
	controls := 0
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) == 3 && f[0] == "CONTROL" {
			controls++
			if f[2] == "0" {
				t.Errorf("the counters miss an allocation made through %s", f[1])
			}
		}
	}
	if controls != 5 {
		t.Errorf("want 5 control lines, got %d\n%s", controls, out)
	}
	for name := range probedOps {
		if !seen[name] {
			t.Errorf("the probe did not run %s", name)
		}
	}
	if err != nil && !t.Failed() {
		t.Fatalf("probe: %v\n%s", err, out)
	}
}
