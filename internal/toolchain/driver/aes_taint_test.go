package driver_test

import (
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	irDefineFull = regexp.MustCompile(`(?ms)^define ([^\n]*?)@"([^"]+)"\(([^\n]*)\)[^\n]*\{\n(.*?)\n\}`)
	irSSA        = regexp.MustCompile(`%[A-Za-z0-9_.]+`)
	irAssign     = regexp.MustCompile(`^\s*(%[A-Za-z0-9_.]+) = (.*)$`)
	irCall       = regexp.MustCompile(`\bcall\b.*?\s(?:@("?[^\s(]+"?)|(%[A-Za-z0-9_.]+))\((.*)\)[^)]*$`)
	constInt     = regexp.MustCompile(`^i\d+ (-?\d+)$`)
	globalTok    = regexp.MustCompile(`@\.s\d+`)
	extractIdx   = regexp.MustCompile(`((?:, \d+)+)\s*$`)
	gepConst     = regexp.MustCompile(`, i(?:32|64) (-?\d+)`)
	stringConst  = regexp.MustCompile(`(?m)^(@\.s\d+) = [^\n]*c"([^"\\]*)\\00"`)
	registryOp   = regexp.MustCompile(`(?m)^op (\d+) (\w+) \w+ \(([^)]*)\)`)
)

type irFunc struct {
	name   string
	params []string
	ptypes []string
	lines  []string
	asm    bool
}

func ssaTokens(s string) []string { return irSSA.FindAllString(s, -1) }

func splitTop(s string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(', '{', '[':
			depth++
		case ')', '}', ']':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if tail := strings.TrimSpace(s[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

func parseIRFuncs(ir string) map[string]*irFunc {
	out := map[string]*irFunc{}
	for _, m := range irDefineFull.FindAllStringSubmatch(ir, -1) {
		f := &irFunc{name: m[2], lines: strings.Split(m[4], "\n")}
		for _, p := range splitTop(m[3]) {
			if t := ssaTokens(p); len(t) > 0 {
				f.params = append(f.params, t[len(t)-1])
				f.ptypes = append(f.ptypes, strings.TrimSpace(p))
			}
		}
		f.asm = strings.Contains(m[4], "asm sideeffect")
		out[f.name] = f
	}
	return out
}

// stdOp is one row of the op registry: the classes of its operands and the std functions it implements.
type stdOp struct {
	keys    []string
	classes []string
}

// registryOps reads the id, operand classes and std keys of every op from ops/stdops.reg, so the checker names an op by its std function.
func registryOps() map[int]*stdOp {
	data, err := os.ReadFile("../../compiler/mir/ops/stdops.reg")
	if err != nil {
		panic(err)
	}
	out := map[int]*stdOp{}
	var cur *stdOp
	for _, line := range strings.Split(string(data), "\n") {
		if m := registryOp.FindStringSubmatch(line); m != nil {
			id, _ := strconv.Atoi(m[1])
			cur = &stdOp{}
			for _, c := range strings.Split(m[3], ",") {
				cur.classes = append(cur.classes, strings.TrimSpace(c))
			}
			out[id] = cur
		} else if strings.HasPrefix(line, "key ") && cur != nil {
			cur.keys = append(cur.keys, strings.TrimSpace(strings.TrimPrefix(line, "key ")))
		} else if strings.HasPrefix(line, "op ") {
			cur = nil
		}
	}
	return out
}

// oblivious lists the runtime calls that move, box or free data without its value choosing an address or a branch. The result carries the taint of the arguments.
var oblivious = map[string]string{
	"rt_retain": "reference count", "rt_release": "reference count", "rt_release_outer": "reference count, returns a public status", "rt_drop": "frees storage",
	"rt_drop_outer": "frees storage", "rt_sweep_release": "frees storage", "rt_unwind_enter": "cleanup bookkeeping", "rt_unwind_leave": "cleanup bookkeeping",
	"rt_outer_fatal": "aborts on a public status", "rt_panic": "aborts with a fixed message", "rt_unit": "builds the unit value", "rt_cell_init": "moves a value into a cell",
	"rt_cell_take": "moves a value out of a cell", "rt_cellget": "reads a cell", "rt_cellset_swap": "swaps a cell's value", "rt_int": "boxes an integer", "rt_int_val": "unboxes an integer",
	"rt_field": "reads a record field by constant index", "rt_field_move": "moves a record field", "rt_setfield_swap": "writes a record field by constant index", "rt_record": "builds a record",
	"rt_variant": "builds a variant", "rt_nullary": "builds a variant without payload", "rt_payload": "reads a variant payload", "rt_isvariant": "tests a variant tag, which is public here",
	"rt_truth": "unboxes a Bool", "rt_d_len": "a length is public", "rt_bytes_data": "takes a data address for an asm operand",
}

// publicStatus are the oblivious calls whose result is a public status or a tag, not a value derived from their arguments.
var publicStatus = map[string]bool{"rt_release": true, "rt_release_outer": true, "rt_drop": true, "rt_drop_outer": true, "rt_sweep_release": true, "rt_isvariant": true, "rt_d_len": true}

// dataOperands are the operand positions of an op whose value is data copied or stored, never an index, bound or length.
var dataOperands = map[string][]int{
	"prelude.ByteBuffer.set": {2}, "prelude.ByteBuffer.setU64": {2},
}

// readOps return bytes read from a buffer, which are secret whatever the operands were.
var readOps = map[string]bool{"prelude.ByteBuffer.get": true, "prelude.ByteBuffer.getU64": true, "prelude.Bytes.get": true}

// publicResult are functions whose result is public by contract: a counter block and a tweak block are inputs the caller states in the clear.
var publicResult = map[string]bool{"std/crypto/aes.counterOf": true, "std/crypto/aes.Tweak.fromBlock": true}

func isAggType(ty string) bool { return strings.HasPrefix(ty, `%"`) || strings.HasPrefix(ty, "{") }

type loc struct{ base, key string }

type fnTaint struct {
	vals   map[string]bool
	agg    map[string]map[string]bool
	fields map[string]map[string]bool
	ptr    map[string]loc
	holds  map[string]loc
	arrays map[string]bool
}

type taintState struct {
	funcs   map[string]*irFunc
	consts  map[string]string
	ops     map[int]*stdOp
	fn      map[string]*fnTaint
	param   map[string]map[int]map[string]bool
	out     map[string]map[int]map[string]bool
	ret     map[string]map[string]bool
	active  map[string]bool
	found   map[string]bool
	changed bool
}

func (t *fnTaint) resolve(tok string) loc {
	l, ok := t.ptr[tok]
	if !ok {
		l = loc{tok, ""}
	}
	if l.key == "" && t.arrays[l.base] {
		l.key = "0"
	}
	return l
}

func overlaps(a, b string) bool {
	return a == b || a == "" || b == "" || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// keysOf lists the tainted parts of what a pointer token points at, relative to it; "" means all of it.
func (t *fnTaint) keysOf(tok string) map[string]bool {
	out := map[string]bool{}
	if t.vals[tok] {
		out[""] = true
	}
	for k := range t.agg[tok] {
		out[k] = true
	}
	l := t.resolve(tok)
	for k := range t.fields[l.base] {
		switch {
		case !overlaps(k, l.key):
		case k == l.key || l.key != "" && strings.HasPrefix(l.key, k+"/"):
			out[""] = true
		case l.key == "":
			out[k] = true
		default:
			out[strings.TrimPrefix(k, l.key+"/")] = true
		}
	}
	return out
}

// constArg is the constant integer operand at position i of a call, as a field key.
func constArg(args []string, i int) string {
	if i < len(args) {
		if m := constInt.FindStringSubmatch(args[i]); m != nil {
			return m[1]
		}
	}
	return ""
}

func idxKey(s string) string {
	return strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(s), ", "), ", ", "/")
}

// subKeys are the tainted parts of the field idx of an aggregate value, relative to that field.
func (t *fnTaint) subKeys(tok, idx string) map[string]bool {
	out := map[string]bool{}
	for k := range t.keysOf(tok) {
		switch {
		case k == "" || k == idx || strings.HasPrefix(idx, k+"/"):
			out[""] = true
		case strings.HasPrefix(k, idx+"/"):
			out[strings.TrimPrefix(k, idx+"/")] = true
		}
	}
	return out
}

func (t *fnTaint) isT(tok string) bool { return len(t.keysOf(tok)) > 0 }

func join(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "/" + b
}

func (s *taintState) markVal(fn, v string) {
	if v != "" && !s.fn[fn].vals[v] {
		s.fn[fn].vals[v] = true
		s.changed = true
	}
}

func (s *taintState) markAgg(fn, v string, keys map[string]bool) {
	t := s.fn[fn]
	if v == "" || len(keys) == 0 {
		return
	}
	if t.agg[v] == nil {
		t.agg[v] = map[string]bool{}
	}
	for k := range keys {
		if !t.agg[v][k] {
			t.agg[v][k] = true
			s.changed = true
		}
	}
}

func isAggregate(callText string) bool {
	ty := strings.TrimSpace(strings.TrimPrefix(callText[strings.Index(callText, "call ")+5:], "ptr"))
	return strings.HasPrefix(callText[strings.Index(callText, "call ")+5:], "%\"") || strings.HasPrefix(ty, "{")
}

func (s *taintState) markKey(fn, tok, rel string) {
	t := s.fn[fn]
	l := t.resolve(tok)
	key := join(l.key, rel)
	if t.fields[l.base] == nil {
		t.fields[l.base] = map[string]bool{}
	}
	if !t.fields[l.base][key] {
		t.fields[l.base][key] = true
		s.changed = true
	}
}

func (s *taintState) markLoc(fn, tok string) { s.markKey(fn, tok, "") }

const aesPrefix = "std/crypto/aes."

// aesSecretFlows follows secrets (plane words, buffer reads) through the whole emitted IR, across calls, results and written pointees;
// a secret reaching an index, a branch, an indirect call or a runtime call off the oblivious list is a finding, and so is anything unclassified.
func aesSecretFlows(ir string) []string {
	s := &taintState{funcs: parseIRFuncs(ir), consts: map[string]string{}, ops: registryOps(), fn: map[string]*fnTaint{},
		param: map[string]map[int]map[string]bool{}, out: map[string]map[int]map[string]bool{}, ret: map[string]map[string]bool{}, active: map[string]bool{}}
	for _, m := range stringConst.FindAllStringSubmatch(ir, -1) {
		s.consts[m[1]] = m[2]
	}
	for n, f := range s.funcs {
		s.param[n] = map[int]map[string]bool{}
		s.out[n] = map[int]map[string]bool{}
		if strings.HasPrefix(n, aesPrefix) && !f.asm {
			s.active[n] = true
		}
	}
	for pass := 0; pass < 120; pass++ {
		s.changed = false
		s.found = map[string]bool{}
		var names []string
		for n := range s.active {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			s.scan(s.funcs[n])
		}
		if !s.changed {
			break
		}
	}
	var out []string
	for k := range s.found {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *taintState) scan(f *irFunc) {
	if s.fn[f.name] == nil {
		s.fn[f.name] = &fnTaint{vals: map[string]bool{}, agg: map[string]map[string]bool{}, fields: map[string]map[string]bool{}, ptr: map[string]loc{}, holds: map[string]loc{}, arrays: map[string]bool{}}
		for _, line := range f.lines {
			if m := irCall.FindStringSubmatch(line); m != nil && (m[1] == "rt_std_id" || m[1] == "rt_builtin" || m[1] == "rt_d_try") {
				if a := splitTop(m[3]); len(a) == 3 {
					if tk := ssaTokens(a[2]); len(tk) > 0 {
						s.fn[f.name].arrays[tk[len(tk)-1]] = true
					}
				}
			}
		}
	}
	tn := s.fn[f.name]
	for i, p := range f.params {
		keys := s.param[f.name][i]
		if len(keys) == 0 {
			continue
		}
		switch {
		case strings.HasPrefix(f.ptypes[i], "ptr"):
			for k := range keys {
				s.markKey(f.name, p, k)
			}
			if keys[""] {
				s.markVal(f.name, p)
			}
		case keys[""] || !isAggType(f.ptypes[i]):
			s.markVal(f.name, p)
		default:
			s.markAgg(f.name, p, keys)
		}
	}
	planes := map[string]bool{}
	sink := func(kind, line string) {
		msg := f.name + ": " + kind + ": " + strings.TrimSpace(line)
		if kind == "branch" {
			if tk := ssaTokens(line); len(tk) > 0 {
				for _, l := range f.lines {
					if strings.HasPrefix(strings.TrimSpace(l), tk[0]+" = ") {
						msg += "   <= " + strings.TrimSpace(l)
					}
				}
			}
		}
		s.found[msg] = true
	}
	for _, line := range f.lines {
		t := strings.TrimSpace(line)
		dst, rest := "", t
		if m := irAssign.FindStringSubmatch(line); m != nil {
			dst, rest = m[1], m[2]
		}
		toks := ssaTokens(rest)
		switch {
		case strings.HasPrefix(t, "store "):
			if len(toks) >= 2 && strings.HasPrefix(t, "store ptr ") {
				d := tn.resolve(toks[len(toks)-1])
				tn.holds[d.base+"#"+d.key] = tn.resolve(toks[0])
			}
			if len(toks) >= 2 {
				for k := range tn.keysOf(toks[0]) {
					s.markKey(f.name, toks[len(toks)-1], k)
				}
			}
		case strings.HasPrefix(t, "br i1"), strings.HasPrefix(t, "switch "):
			if len(toks) > 0 && tn.isT(toks[0]) {
				sink("branch", t)
			}
		case strings.HasPrefix(t, "ret ") && len(toks) > 0:
			for k := range tn.keysOf(toks[0]) {
				if s.ret[f.name] == nil {
					s.ret[f.name] = map[string]bool{}
				}
				if !s.ret[f.name][k] {
					s.ret[f.name][k] = true
					s.changed = true
				}
			}
		case strings.HasPrefix(rest, "getelementptr"):
			if len(toks) == 0 {
				continue
			}
			b := tn.resolve(toks[0])
			if strings.HasPrefix(rest, "getelementptr i8, ptr "+toks[0]+", i64 0") {
				tn.ptr[dst] = b
			} else {
				var parts []string
				for _, c := range gepConst.FindAllStringSubmatch(rest, -1) {
					parts = append(parts, c[1])
				}
				if len(parts) > 1 {
					parts = parts[1:]
				}
				tn.ptr[dst] = loc{b.base, join(b.key, strings.Join(parts, ","))}
			}
			if strings.Contains(rest, "aes.Planes") {
				planes[dst] = true
			}
			for _, tk := range toks[1:] {
				if tn.vals[tk] {
					sink("gep index", t)
				}
			}
		case strings.HasPrefix(rest, "load"):
			src := toks[len(toks)-1]
			if strings.HasPrefix(rest, "load ptr,") {
				d := tn.resolve(src)
				if h, ok := tn.holds[d.base+"#"+d.key]; ok {
					tn.ptr[dst] = h
				}
			}
			if dst == "" || !(tn.isT(src) || planes[src]) {
				continue
			}
			if isAggType(strings.TrimSpace(strings.TrimPrefix(rest, "load"))) {
				s.markAgg(f.name, dst, tn.keysOf(src))
				if planes[src] {
					s.markVal(f.name, dst)
				}
			} else {
				s.markVal(f.name, dst)
			}
		case strings.HasPrefix(rest, "extractvalue"):
			idx := extractIdx.FindStringSubmatch(rest)
			if idx == nil || len(toks) == 0 {
				sink("unparsed extractvalue", t)
				continue
			}
			sub := tn.subKeys(toks[0], idxKey(idx[1]))
			if len(sub) == 0 {
				continue
			}
			if isAggType(strings.TrimSpace(strings.TrimPrefix(rest, "extractvalue"))) && !sub[""] {
				s.markAgg(f.name, dst, sub)
			} else {
				s.markVal(f.name, dst)
			}
		case strings.HasPrefix(rest, "insertvalue"):
			idx := extractIdx.FindStringSubmatch(rest)
			if idx == nil || len(toks) < 1 {
				sink("unparsed insertvalue", t)
				continue
			}
			keys := tn.keysOf(toks[0])
			if len(toks) > 1 {
				for k := range tn.keysOf(toks[1]) {
					keys[join(idxKey(idx[1]), k)] = true
				}
			}
			s.markAgg(f.name, dst, keys)
		case strings.Contains(rest, "call "):
			s.scanCall(f, dst, rest, sink)
		case strings.HasPrefix(rest, "invoke "), strings.HasPrefix(rest, "callbr "):
			sink("unparsed call", t)
		default:
			if dst != "" {
				for _, tk := range toks {
					if tn.vals[tk] {
						s.markVal(f.name, dst)
					}
				}
			}
		}
	}
	for i, p := range f.params {
		if keys := tn.keysOf(p); len(keys) > 0 {
			if s.out[f.name][i] == nil {
				s.out[f.name][i] = map[string]bool{}
			}
			for k := range keys {
				if !s.out[f.name][i][k] {
					s.out[f.name][i][k] = true
					s.changed = true
				}
			}
		}
	}
}

func (s *taintState) scanCall(f *irFunc, dst, rest string, sink func(string, string)) {
	m := irCall.FindStringSubmatch(rest)
	if m == nil {
		sink("unparsed call", rest)
		return
	}
	args := splitTop(m[3])
	argTok := make([][]string, len(args))
	var all []string
	for i, a := range args {
		argTok[i] = ssaTokens(a)
		all = append(all, argTok[i]...)
	}
	tn := s.fn[f.name]
	tok := func(i int) string {
		if i < len(argTok) && len(argTok[i]) > 0 {
			return argTok[i][len(argTok[i])-1]
		}
		return ""
	}
	anyT := func(toks []string) bool {
		for _, t := range toks {
			if tn.isT(t) {
				return true
			}
		}
		return false
	}
	taintResult := func() { s.markVal(f.name, dst) }
	if m[2] != "" {
		if anyT(all) {
			sink("indirect call with a secret argument", rest)
			taintResult()
		}
		return
	}
	callee := strings.Trim(m[1], `"`)
	switch {
	case callee == "rt_d_buf_get_word":
		if tn.vals[tok(1)] {
			sink("buffer index", rest)
		}
		taintResult()
		return
	case callee == "rt_d_buf_set_word":
		if tn.vals[tok(1)] {
			sink("buffer index", rest)
		}
		return
	case callee == "rt_d_bytes_get":
		if tn.vals[tok(1)] {
			sink("byte index", rest)
		}
		s.markLoc(f.name, tok(2))
		return
	case strings.HasPrefix(callee, "llvm.memcpy"), strings.HasPrefix(callee, "llvm.memmove"):
		if tn.isT(tok(2)) {
			sink("copy length", rest)
		}
		if tn.isT(tok(1)) {
			for k := range tn.keysOf(tok(1)) {
				s.markKey(f.name, tok(0), k)
			}
		}
		return
	case strings.HasPrefix(callee, "llvm.memset"):
		if tn.isT(tok(2)) {
			sink("fill length", rest)
		}
		return
	case strings.HasPrefix(callee, "llvm."):
		if anyT(all) {
			taintResult()
		}
		return
	case callee == "std/secret.SecretLimbs.get":
		taintResult()
		return
	case publicResult[callee], strings.HasPrefix(callee, "std/secret.") && strings.HasSuffix(callee, ".declassify"):
		return
	case callee == "rt_std_id", callee == "rt_builtin", callee == "rt_d_try":
		s.scanStdOp(f, dst, callee, argTok, rest, sink)
		return
	}
	if _, ok := oblivious[callee]; ok && s.funcs[callee] == nil {
		switch callee {
		case "rt_retain", "rt_cellget", "rt_cell_take":
			if len(argTok) > 0 && len(argTok[0]) > 0 && dst != "" {
				tn.ptr[dst] = tn.resolve(tok(0))
			}
		case "rt_cell_init":
			tn.ptr[tok(0)] = tn.resolve(tok(1))
		case "rt_setfield_swap":
			if tn.isT(tok(2)) {
				s.markKey(f.name, tok(0), constArg(args, 1))
			}
		case "rt_field", "rt_field_move":
			for k := range tn.keysOf(tok(0)) {
				if overlaps(k, constArg(args, 1)) {
					taintResult()
				}
			}
			return
		case "rt_record":
			if len(argTok) == 3 && len(argTok[2]) > 0 {
				arr := tn.resolve(argTok[2][len(argTok[2])-1])
				for k := range tn.fields[arr.base] {
					if overlaps(k, arr.key) {
						s.markKey(f.name, dst, strings.Split(strings.TrimPrefix(strings.TrimPrefix(k, arr.key), "/"), "/")[0])
					}
				}
				if tn.vals[argTok[2][len(argTok[2])-1]] {
					s.markKey(f.name, dst, "")
				}
			}
			return
		}
		if anyT(all) && !publicStatus[callee] {
			taintResult()
		}
		return
	}
	g := s.funcs[callee]
	if g == nil {
		if anyT(all) {
			sink("secret argument into runtime call "+callee, rest)
		}
		return
	}
	if g.asm {
		if anyT(all) {
			taintResult()
		}
		return
	}
	if !s.active[callee] {
		s.active[callee] = true
		s.changed = true
	}
	for i, tk := range argTok {
		keys := map[string]bool{}
		for _, t := range tk {
			for k := range tn.keysOf(t) {
				keys[k] = true
			}
		}
		for k := range keys {
			if s.param[callee][i] == nil {
				s.param[callee][i] = map[string]bool{}
			}
			if !s.param[callee][i][k] {
				s.param[callee][i][k] = true
				s.changed = true
			}
		}
		if len(tk) > 0 {
			for k := range s.out[callee][i] {
				s.markKey(f.name, tk[len(tk)-1], k)
			}
		}
	}
	if keys := s.ret[callee]; len(keys) > 0 {
		if keys[""] || !isAggregate(m[0]) {
			taintResult()
		} else {
			s.markAgg(f.name, dst, keys)
		}
	}
}

// scanStdOp judges a std op or builtin lowered to a packed-argument runtime call: its integer operands (index, bound, length, size)
// must be public, and only the operands named in dataOperands, or non-integer containers, may carry secrets.
func (s *taintState) scanStdOp(f *irFunc, dst, callee string, argTok [][]string, rest string, sink func(string, string)) {
	tn := s.fn[f.name]
	if len(argTok) != 3 || len(argTok[2]) == 0 {
		sink("unparsed runtime call", rest)
		return
	}
	arr := argTok[2][len(argTok[2])-1]
	taintedAt := map[int]bool{}
	argc := 0
	if len(argTok[1]) == 0 {
		if m := regexp.MustCompile(`i32 (\d+), ptr`).FindStringSubmatch(rest); m != nil {
			argc, _ = strconv.Atoi(m[1])
		}
	}
	l := tn.resolve(arr)
	for k := range tn.fields[l.base] {
		if !overlaps(k, l.key) {
			continue
		}
		rel := k
		if l.key != "" {
			rel = strings.TrimPrefix(strings.TrimPrefix(k, l.key), "/")
		}
		if i, err := strconv.Atoi(strings.Split(rel, "/")[0]); err == nil {
			taintedAt[i] = true
		} else {
			for i := 0; i < argc || i < 8; i++ {
				taintedAt[i] = true
			}
		}
	}
	if tn.vals[arr] {
		for i := 0; i < 8; i++ {
			taintedAt[i] = true
		}
	}
	has := len(taintedAt) > 0
	var key string
	var classes []string
	switch callee {
	case "rt_builtin":
		name := ""
		if g := globalTok.FindString(rest); g != "" {
			name = s.consts[g]
		}
		if name == "" {
			sink("unresolved builtin", rest)
			return
		}
		key = "builtin " + name
	default:
		id := -1
		if m := regexp.MustCompile(`@` + callee + `\(i32 (\d+)`).FindStringSubmatch(rest); m != nil {
			id, _ = strconv.Atoi(m[1])
		}
		op := s.ops[id]
		if op == nil || len(op.keys) == 0 {
			if has {
				sink("secret argument into unnamed op "+strconv.Itoa(id), rest)
			}
			return
		}
		key, classes = op.keys[0], op.classes
	}
	if readOps[key] {
		s.markVal(f.name, dst)
	}
	if !has {
		return
	}
	for i := range taintedAt {
		isData := false
		for _, d := range dataOperands[key] {
			isData = isData || d == i
		}
		container := i < len(classes) && classes[i] != "int"
		if !isData && !container {
			sink("secret operand "+strconv.Itoa(i)+" of "+key, rest)
		}
	}
	s.markVal(f.name, dst)
}
