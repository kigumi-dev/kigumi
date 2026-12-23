package llgen_test

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"kigumi/internal/backend/llgen"
	opdef "kigumi/internal/compiler/mir/ops"
)

var (
	stdIdCallRe = regexp.MustCompile(`@rt_std_id\(i32 (\d+),`)
	keyedCallRe = regexp.MustCompile(`call \S+ @(rt_std|rt_std_bind|rt_stditem_init)\(`)
)

// stdUseCases are programs whose emitted IR the runtime op selection must cover; a std function used as a
// value or as a witness keeps the keyed dispatch.
var stdUseCases = map[string]string{
	"plain":   "print \"hello\"\n",
	"text":    "let s = \"  a,b  \"\nprint \"${s.trim().split(\",\").len()}\"\n",
	"map":     "import map from std/map\nlet mut m = map.empty[String, Int]()\nm.set(\"a\", 1)\nprint \"${m.len()}\"\n",
	"fnvalue": "import math from std/math\nfn apply[A, R](f: fn(A) -> R, a: A) -> R { f(a) }\nlet root: fn(Float) -> Float = math.sqrt\nprint \"${apply(root, 4.0)}\"\n",
}

func TestStdOpMacrosCoverTheIR(t *testing.T) {
	t.Parallel()
	for name, src := range stdUseCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out := llgen.EmitProgram(plannedProgram(t, src), llgen.EmitOptions{})
			if len(out.StdOps) == 0 || out.StdOps[0] != "KIGUMI_OP_SELECT" {
				t.Fatalf("StdOps = %v, want KIGUMI_OP_SELECT first", out.StdOps)
			}
			for _, m := range stdIdCallRe.FindAllStringSubmatch(out.IR, -1) {
				id, _ := strconv.Atoi(m[1])
				if want := llgen.OpMacro(opdef.Registry.Ops[id].Name); !slices.Contains(out.StdOps, want) {
					t.Errorf("the IR calls rt_std_id(%d) but StdOps lacks %s: %v", id, want, out.StdOps)
				}
			}
			keyed := keyedCallRe.MatchString(out.IR)
			dyn := slices.Contains(out.StdOps, "KIGUMI_STD_DYNAMIC")
			if dyn != keyed {
				t.Errorf("KIGUMI_STD_DYNAMIC = %v but the IR has a keyed std call = %v", dyn, keyed)
			}
			if want := name == "map" || name == "fnvalue"; dyn != want {
				t.Errorf("KIGUMI_STD_DYNAMIC = %v, want %v: %s", dyn, want, strings.Join(out.StdOps, " "))
			}
		})
	}
}

func TestStdOpOfMatchesSuffixesOnlyAfterADot(t *testing.T) {
	t.Parallel()
	h := llgen.StdOpHeader(opdef.Registry)
	guard := strings.Index(h, "    if (dot) {\n")
	if guard < 0 {
		t.Fatal("rt_std_op_of does not guard the suffix matches on a dot, as mir.StdOpFor does")
	}
	end := guard + strings.Index(h[guard:], "\n    }\n")
	for _, op := range opdef.Registry.Ops {
		for _, s := range op.Suffixes {
			at := strings.Index(h, `!strcmp(m, "`+s+`")`)
			if at < guard || at > end {
				t.Errorf("suffix %q of %s is matched outside the dot guard", s, op.Name)
			}
		}
	}
}

func TestStdDispatchDefinesTheUsedOps(t *testing.T) {
	t.Parallel()
	for name, src := range stdUseCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out := llgen.EmitProgram(plannedProgram(t, src), llgen.EmitOptions{PerOp: true})
			used := stdIdCallRe.FindAllStringSubmatch(out.IR, -1)
			want := len(used) > 0 || keyedCallRe.MatchString(out.IR)
			if !slices.Contains(out.StdOps, "KIGUMI_STD_PERFN") {
				t.Fatalf("StdOps = %v, want KIGUMI_STD_PERFN", out.StdOps)
			}
			if got := strings.Contains(out.IR, "define ptr @rt_std_id("); got != want {
				t.Fatalf("rt_std_id defined = %v with %d calls", got, len(used))
			}
			if strings.Contains(out.IR, "declare ptr @rt_std_id(") && strings.Contains(out.IR, "define ptr @rt_std_id(") {
				t.Errorf("rt_std_id is declared and defined")
			}
			for _, m := range used {
				id, _ := strconv.Atoi(m[1])
				if want := "call ptr @rt_std_op_" + opdef.Registry.Ops[id].Name + "(i32 %n, ptr %a)"; !strings.Contains(out.IR, want) {
					t.Errorf("rt_std_id does not reach op %d: want %q", id, want)
				}
			}
		})
	}
}
