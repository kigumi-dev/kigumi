package driver_test

import (
	"regexp"
	"strings"
	"testing"
)

var (
	x86Mem      = regexp.MustCompile(`(-?\w*)\((%\w+)?(?:,(%\w+)(?:,\d)?)?\)`)
	x86Indirect = regexp.MustCompile(`^\s*jmpq?\s+\*`)
	a64Mem      = regexp.MustCompile(`\[\s*(\w+)\s*(?:,\s*([^\]]*))?\]`)
	a64RegAdd   = regexp.MustCompile(`^\s*add\s+(\w+),\s*(\w+),\s*([xw]\d+)`)
	a64Branch   = regexp.MustCompile(`^\s*br\s+x\d+`)
	rvRegAdd    = regexp.MustCompile(`^\s*(?:add|addw|sh[123]add(?:\.uw)?|add\.uw)\s+(\w+),\s*(\w+),\s*(\w+)\s*$`)
	rvMove      = regexp.MustCompile(`^\s*mv\s+(\w+),\s*(\w+)\s*$`)
	rvMem       = regexp.MustCompile(`^\s*(?:l[bhwd]u?|s[bhwd]|fl[wd]|fs[wd])\s+\w+,\s*-?\d*\((\w+)\)`)
	rvJump      = regexp.MustCompile(`^\s*jr\s`)
	rvDef       = regexp.MustCompile(`^\s*\w+(?:\.\w+)?\s+(\w+),`)
)

// indirectSoon reports an indirect jump within the next few instructions: the load before it reads a jump table.
func indirectSoon(lines []string, i int, indirect *regexp.Regexp) bool {
	seen := 0
	for _, l := range lines[i+1:] {
		if strings.TrimSpace(l) == "" || strings.HasSuffix(strings.TrimSpace(l), ":") || strings.HasPrefix(strings.TrimSpace(l), ".") {
			continue
		}
		if indirect.MatchString(l) {
			return true
		}
		if seen++; seen > 4 {
			break
		}
	}
	return false
}

// indexedMemoryOperand returns the first load or store whose address adds an index register to a base (in the operand or an add / lea feeding it);
// a load feeding an indirect jump is a jump-table read on a public switch value, which the IR check covers.
func indexedMemoryOperand(triple, body string) string {
	lines := strings.Split(body, "\n")
	addr := map[string]bool{}
	for i, line := range lines {
		switch triple {
		case "x86_64-linux-musl":
			if op := x86Check(lines, i, line, addr); op != "" {
				return op
			}
		case "aarch64-linux-musl":
			if op := a64Check(lines, i, line, addr); op != "" {
				return op
			}
		case "riscv64-linux-musl":
			if op := rvCheck(lines, i, line, addr); op != "" {
				return op
			}
		}
	}
	return ""
}

func x86Check(lines []string, i int, line string, addr map[string]bool) string {
	f := strings.Fields(strings.ReplaceAll(line, ",", " , "))
	if len(f) == 0 || strings.HasSuffix(f[0], ":") || strings.HasPrefix(f[0], ".") {
		return ""
	}
	mn := f[0]
	ops := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), mn))
	m := x86Mem.FindStringSubmatch(ops)
	last := ""
	if len(f) >= 2 {
		last = f[len(f)-1]
	}
	switch {
	case x86Indirect.MatchString(line) || strings.HasPrefix(mn, "jmp"):
		return ""
	case strings.HasPrefix(mn, "lea"):
		if m != nil && m[3] != "" && !strings.Contains(m[0], "%rip") {
			addr[last] = true
		} else {
			delete(addr, last)
		}
		return ""
	case m != nil && (m[3] != "" || addr[m[2]]):
		if indirectSoon(lines, i, x86Indirect) {
			return ""
		}
		return strings.TrimSpace(line)
	case strings.HasPrefix(mn, "add") && len(f) >= 4 && strings.HasPrefix(f[1], "%"):
		addr[last] = true
	case strings.HasPrefix(mn, "mov") && len(f) == 4 && strings.HasPrefix(f[1], "%") && strings.HasPrefix(last, "%"):
		if addr[f[1]] {
			addr[last] = true
		} else {
			delete(addr, last)
		}
	case strings.HasPrefix(last, "%") && !strings.HasPrefix(mn, "cmp") && !strings.HasPrefix(mn, "test") && !strings.HasPrefix(mn, "push"):
		delete(addr, last)
	}
	return ""
}

func a64Check(lines []string, i int, line string, addr map[string]bool) string {
	t := strings.TrimSpace(line)
	if m := a64RegAdd.FindStringSubmatch(t); m != nil {
		addr[m[1]] = true
		return ""
	}
	if f := strings.Fields(t); len(f) >= 2 && (strings.HasPrefix(f[0], "ldr") || strings.HasPrefix(f[0], "str") || strings.HasPrefix(f[0], "ldp") || strings.HasPrefix(f[0], "stp") || strings.HasPrefix(f[0], "ld") || strings.HasPrefix(f[0], "st")) {
		if m := a64Mem.FindStringSubmatch(t); m != nil {
			regIndex := m[2] != "" && !strings.HasPrefix(strings.TrimSpace(m[2]), "#") && !strings.HasPrefix(strings.TrimSpace(m[2]), ":")
			if regIndex || addr[m[1]] {
				if indirectSoon(lines, i, a64Branch) {
					return ""
				}
				return t
			}
		}
		return ""
	}
	if f := strings.Fields(strings.ReplaceAll(t, ",", " ")); len(f) >= 2 && !strings.HasPrefix(f[0], "cmp") {
		delete(addr, f[1])
	}
	return ""
}

func rvCheck(lines []string, i int, line string, addr map[string]bool) string {
	if m := rvRegAdd.FindStringSubmatch(line); m != nil {
		addr[m[1]] = true
		return ""
	}
	if m := rvMove.FindStringSubmatch(line); m != nil {
		if addr[m[2]] {
			addr[m[1]] = true
		} else {
			delete(addr, m[1])
		}
		return ""
	}
	if m := rvMem.FindStringSubmatch(line); m != nil {
		if addr[m[1]] && !indirectSoon(lines, i, rvJump) {
			return strings.TrimSpace(line)
		}
		return ""
	}
	if m := rvDef.FindStringSubmatch(line); m != nil && !strings.HasPrefix(strings.TrimSpace(line), "s") {
		delete(addr, m[1])
	}
	return ""
}

func TestAesAddressMatchers(t *testing.T) {
	t.Parallel()
	bad := map[string]string{
		"x86_64-linux-musl":  "\tmovq 8(%rdi,%rax,8), %rcx\n",
		"aarch64-linux-musl": "\tldr x8, [x9, x10, lsl #3]\n",
		"riscv64-linux-musl": "\tadd a1, a1, a2\n\tld a0, 0(a1)\n",
	}
	more := map[string][]string{
		"x86_64-linux-musl":  {"\tleaq (%rax,%rsi,8), %rcx\n\tmovq (%rcx), %rdx\n", "\taddq %rax, %rcx\n\tmovq 8(%rcx), %rdx\n", "\tmovslq (%rax,%rsi,4), %rcx\n\tmovq %rcx, %rdx\n\tnop\n"},
		"aarch64-linux-musl": {"\tadd x8, x9, x10, lsl #3\n\tldr x0, [x8]\n", "\tadrp x8, .LJTI0_0\n\tldr x0, [x9, x10, lsl #3]\n"},
		"riscv64-linux-musl": {"\tadd a1, a1, a2\n\tmv a3, a1\n\tld a0, 0(a3)\n", "\tsh3add.uw a1, a1, a2\n\tld a0, 0(a1)\n", "\tla a2, .LJTI0_0\n\tjr a1\n\tadd a1, a1, a2\n\tld a0, 0(a1)\n"},
	}
	for triple, sample := range bad {
		if indexedMemoryOperand(triple, sample) == "" {
			t.Errorf("%s: missed %q", triple, sample)
		}
		for _, s := range more[triple] {
			if indexedMemoryOperand(triple, s) == "" {
				t.Errorf("%s: missed %q", triple, s)
			}
		}
	}
	good := map[string][]string{
		"x86_64-linux-musl": {
			"\tmovq 8(%rdi), %rcx\n\tmovq -16(%rbp), %rax\n\tleaq k(%rip), %rax\n\tleaq (%rax,%rsi,8), %rcx\n\taddq %rax, %rcx\n\tmovq %rcx, %rdx\n",
			"\tleaq .LJTI0_0(%rip), %rax\n\tmovslq (%rax,%rsi,4), %rcx\n\taddq %rax, %rcx\n\tjmpq *%rcx\n",
			"\tjmpq *.LJTI0_0(,%rax,8)\n",
			"\tleaq (%rax,%rsi,8), %rcx\n\tmovq $0, %rcx\n\tmovq (%rcx), %rdx\n",
		},
		"aarch64-linux-musl": {"\tldr x8, [x9, #8]\n\tldp x1, x2, [sp, #16]\n", "\tadrp x8, .LJTI0_0\n\tadd x8, x8, :lo12:.LJTI0_0\n\tldrsw x9, [x8, x10, lsl #2]\n\tadr x11, .Ltmp\n\tadd x9, x11, x9\n\tbr x9\n"},
		"riscv64-linux-musl": {"\taddi a1, a1, 8\n\tld a0, 8(a1)\n", "\tadd a1, a1, a2\n\tlw a1, 0(a1)\n\tadd a1, a1, a2\n\tjr a1\n"},
	}
	for triple, samples := range good {
		for _, s := range samples {
			if op := indexedMemoryOperand(triple, s); op != "" {
				t.Errorf("%s: flagged %q in %q", triple, op, s)
			}
		}
	}
}

// TestAesKernelsClearTheirRegisters checks each asm kernel on its own: the template ends in a clear of every xmm register it writes,
// no label sits inside or after the clears, so every path through the kernel reaches them, and nothing reads them afterwards.
func TestAesKernelsClearTheirRegisters(t *testing.T) {
	t.Parallel()
	_, ir := aesCTIR(t, "x86_64-linux-musl", stdDir())
	blocks := regexp.MustCompile(`asm sideeffect inteldialect "([^"]*)"`).FindAllStringSubmatch(ir, -1)
	kernels := 0
	for _, b := range blocks {
		if !strings.Contains(b[1], "aes") {
			continue
		}
		kernels++
		if msg := kernelClearProblem(strings.Split(b[1], `\0A`)); msg != "" {
			t.Errorf("kernel %d: %s", kernels, msg)
		}
	}
	if kernels != 5 {
		t.Fatalf("found %d AES-NI kernels, want 5", kernels)
	}
	clean := []string{"movdqu xmm0, [r11]", "jz L9", "movq r14, xmm0", "L9:", "pxor xmm0, xmm0"}
	if msg := kernelClearProblem(clean); msg != "" {
		t.Errorf("a clean kernel was refused: %s", msg)
	}
	bad := map[string][]string{
		"missing clear":       {"movdqu xmm1, [r11]", "pxor xmm0, xmm0"},
		"label after clears":  {"jz L9", "movdqu xmm0, [r11]", "pxor xmm0, xmm0", "L9:"},
		"use after clears":    {"movdqu xmm0, [r11]", "pxor xmm0, xmm0", "movdqu xmm1, xmm0"},
		"movaps write":        {"movdqu xmm0, [r11]", "movaps xmm5, xmm0", "pxor xmm0, xmm0"},
		"por write":           {"por xmm6, xmm0", "pxor xmm0, xmm0"},
		"pinsrq write":        {"pinsrq xmm7, rax, 1", "pxor xmm0, xmm0"},
		"vmovdqu ymm write":   {"vmovdqu ymm2, [r11]", "pxor xmm0, xmm0"},
		"upper-case register": {"MOVDQU XMM3, [r11]", "pxor xmm0, xmm0"},
		"relative jump":       {"test rdx, rdx", "jz $+40", "movdqu xmm0, [r11]", "pxor xmm0, xmm0"},
		"jump to a symbol":    {"jz some_symbol", "movdqu xmm0, [r11]", "pxor xmm0, xmm0"},
		"jump through a reg":  {"jmp rax", "movdqu xmm0, [r11]", "pxor xmm0, xmm0"},
		"clear inside a loop": {"L1:", "movdqu xmm0, [r11]", "pxor xmm0, xmm0", "dec rdx", "jnz L1"},
		"call in the kernel":  {"movdqu xmm0, [r11]", "call helper", "pxor xmm0, xmm0"},
	}
	for name, ins := range bad {
		if kernelClearProblem(ins) == "" {
			t.Errorf("%s went unseen", name)
		}
	}
}

var (
	vecReg     = regexp.MustCompile(`(?i)^[xyz]mm\d+$`)
	asmLabel   = regexp.MustCompile(`^([\w$:{}]+):$`)
	noXMMWrite = map[string]bool{"cmp": true, "test": true, "comiss": true, "comisd": true, "ucomiss": true, "ucomisd": true, "ptest": true, "vptest": true}
)

// kernelClearProblem fails closed: every instruction writing a vector register must be cleared by the trailing `pxor r, r` run,
// jumps must stay inside the template, and an unreadable line is a problem.
func kernelClearProblem(ins []string) string {
	written := map[string]bool{}
	labels := map[string]int{}
	var jumps []string
	type row struct {
		mn  string
		ops []string
	}
	rows := make([]row, len(ins))
	for i, raw := range ins {
		l := strings.TrimSpace(raw)
		switch {
		case l == "" || strings.HasPrefix(l, "."):
			rows[i] = row{mn: "."}
			continue
		case asmLabel.MatchString(l):
			labels[asmLabel.FindStringSubmatch(l)[1]] = i
			rows[i] = row{mn: ":"}
			continue
		}
		f := strings.Fields(l)
		mn := strings.ToLower(f[0])
		ops := splitTop(strings.TrimSpace(strings.TrimPrefix(l, f[0])))
		rows[i] = row{mn, ops}
		switch {
		case mn == "call" || mn == "ret" || mn == "syscall" || strings.HasPrefix(mn, "int"):
			return "the kernel contains `" + l + "`"
		case strings.HasPrefix(mn, "j") || strings.HasPrefix(mn, "loop"):
			if len(ops) != 1 {
				return "cannot read the jump `" + l + "`"
			}
			jumps = append(jumps, ops[0])
		case len(ops) > 0 && vecReg.MatchString(ops[0]) && !noXMMWrite[mn]:
			written[strings.ToLower(ops[0])] = true
		}
	}
	for _, target := range jumps {
		if _, ok := labels[target]; !ok {
			return "a jump to `" + target + "` leaves the template or cannot be followed"
		}
	}
	cut := len(rows)
	for cut > 0 {
		r := rows[cut-1]
		if r.mn == ":" || r.mn == "." {
			break
		}
		if r.mn != "pxor" || len(r.ops) != 2 || !strings.EqualFold(r.ops[0], r.ops[1]) || !vecReg.MatchString(r.ops[0]) {
			break
		}
		cut--
	}
	cleared := map[string]bool{}
	for _, r := range rows[cut:] {
		cleared[strings.ToLower(r.ops[0])] = true
	}
	for reg := range written {
		if !cleared[reg] {
			return reg + " is written and not cleared at the end"
		}
	}
	for name, at := range labels {
		if at >= cut {
			return "label " + name + " is placed in or after the clears, so a jump to it skips them"
		}
	}
	return ""
}
