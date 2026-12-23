package driver_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kigumi/internal/backend/llgen"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/driver"
)

const summaryIRPrelude = `import {Box} from std/alloc

type Nm = {
    pub name String
    pub mut n Int
}

type W = {
    pub mut nm Nm
    pub mut k Int
}

type Pt = {
    pub mut x Int
    pub mut y Int
}

type Tag = A | B(v: Int) | C(nm: Nm)

type Tree = Leaf(v: Int) | Node(kids: [Tree; 2])

fn mk() -> Nm { Nm { name: "a", n: 1 } }
fn take(n: Nm) -> Int { n.n }
fn takeW(w: W) -> Int { w.k }
fn takeT(t: Tag) -> Int { match t { A -> 0, B(v) -> v, C(c) -> c.n } }
fn takeP(p: Pt) -> Int { p.x }

fn applyGen[F: Fn[fn(Int) -> Bool]](f: F) -> Bool {
    f(1)
}

fn applyDyn(f: fn(Int) -> Bool) -> Bool {
    f(1)
}

fn putI(r: &mut Int, i: Int) { *r = i }
fn putF(p: &mut Pt, f: Float) { p.x = 1 }
fn callI(f: fn(Int) -> Bool, x: Int) -> Bool { f(x) }
fn fwdI(r: &mut Int, i: Int) { putI(r, i) }

`

var allocatingCall = regexp.MustCompile(`call [^@\n]*@(rt_copy|rt_copy_mut|rt_record|rt_variant|rt_array|rt_closure|rt_future_new|malloc|calloc|rt_float|rt_box_int128)\(|call [^@\n]*@(rt_int|rt_char)\([a-z0-9]+ %`)

// summaryBodies compiles src and returns the allocating runtime calls in the bodies whose summary says
// they never allocate, and that summary for each probe function.
func summaryBodies(t *testing.T, src string) (rejected string, checked int, holes []string, summary map[string]bool) {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "mod.kg"), []byte("Module {\n    name: \"probe\"\n}\nToolchain { kigumi: Kigumi { version: \">=0.1\" } }\n"), 0o644)
	os.MkdirAll(filepath.Join(root, "main"), 0o755)
	os.WriteFile(filepath.Join(root, "main", "main.kg"), []byte(src), 0o644)
	std, _ := filepath.Abs("../../../std")
	m, err := driver.LoadModule(root, driver.LoadOptions{Compiler: testCompiler(), StdRoot: std, Entry: "main/main.kg"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := driver.Analyze(m)
	if err != nil {
		return "analyze: " + err.Error(), 0, nil, nil
	}
	if a.Res.HasErrors() {
		return a.Res.Render(), 0, nil, nil
	}
	audited, summary := map[string]bool{}, map[string]bool{}
	for _, f := range a.Prog.Funcs {
		if f.Ent == 0 || !strings.HasPrefix(f.Name, "probe/main.") {
			continue
		}
		switch e := a.Res.Entity(f.Ent); e.Kind {
		case sem.EntClosure, sem.EntFn:
			audited[f.Name] = a.Res.Summary(f.Ent).Noalloc
			summary[f.Name] = audited[f.Name]
		}
	}
	ir := llgen.EmitProgram(a.Prog, llgen.EmitOptions{}).IR
	for _, chunk := range strings.Split(ir, "\ndefine ")[1:] {
		head, _, _ := strings.Cut(chunk, "\n}\n")
		name := strings.Trim(head[strings.Index(head, "@")+1:strings.Index(head, "(")], `"`)
		if !audited[name] {
			continue
		}
		checked++
		for _, mm := range allocatingCall.FindAllStringSubmatch(head, -1) {
			holes = append(holes, name+" -> "+mm[1]+mm[2])
		}
	}
	return "", checked, holes, summary
}

// reject is "allocates" when the summary must say so, or "summary-conservative" when the body does not but the inferred summary still says it does.
type summaryProbe struct {
	src    string
	reject string
}

var summaryProbes = []summaryProbe{
	{"fn p0(n: Nm) -> Int { let mut m = n\n m.n = 4\n n.n }", "allocates"},
	{"fn p1(a: &Array[Nm]) -> Int { if a.get(0) is Some(v) { v.n } else { 0 } }", "allocates"},
	{"fn p2(xs: [Nm; 2]) -> Int { let mut t = 0\n for x in xs { t = t + x.n }\n t }", ""},
	{"fn p3(w: &mut W, q: Nm) -> Int { w.nm = q\n q.n }", "allocates"},
	{"fn p4(n: Nm) -> Int { take(n) + take(n) }", ""},
	{"fn p5(n: Nm) -> Int { let w = W { nm: n, k: 1 }\n w.k + n.n }", "allocates"},
	{"fn p6(n: Nm, xs: &mut [Nm; 2]) -> Int { xs[0] = n\n xs[1] = n\n 0 }", "allocates"},
	{"fn p7(xs: &[Nm; 2]) -> Int { let t = xs[0]\n t.n }", ""},
	{"fn p8(w: &W) -> Int { let a = w.nm\n let b = w.nm\n a.n + b.n }", ""},
	{"fn p9(w: &W) -> Int { take(w.nm) }", ""},
	{"fn p10(w: W) -> Int { takeW(w) + takeW(w) }", ""},
	{"fn p11(t: Tag) -> Int { takeT(t) + takeT(t) }", ""},
	{"fn p12(t: &Tag) -> Int { match t { A -> 0, B(v) -> v, C(c) -> take(c) } }", "allocates"},
	{"fn p13(o: Option[Nm]) -> Int { match o { Some(v) -> take(v), None -> 0 } }", ""},
	{"fn p14(w: &mut W, v: Nm) { let tmp = w.nm\n w.nm = v\n w.nm = tmp }", "allocates"},
	{"fn p15(a: &mut Array[Nm]) -> Int { a.withMut(0, (x) => { x.n = 3 })\n 0 }", "allocates"},
	{"fn p16(n: Nm) -> Int { let f = () => n.n\n f() }", "allocates"},
	{"fn p17(p: Pt) -> Int { let q = p\n takeP(q) + takeP(p) }", ""},
	{"fn p18(p: &Pt) -> Int { let q = p\n q.x }", ""},
	{"fn p19(xs: &Array[Nm]) -> Int { let mut t = 0\n for x in xs { t = t + x.n }\n t }", ""},
	{"fn p20(t: Tree) -> Int { match t { Leaf(v) -> v, Node(kids) -> { let mut k = kids\n k[0] = Leaf(1)\n 0 } } }", "allocates"},
	{"fn p21(w: &W) -> Int { let mut n = w.nm\n n.n = 4\n w.nm.n }", "allocates"},
	{"fn p22(n: Nm) -> Nm { let m = n\n m }", "allocates"},
	{"fn p23(w: &mut W) -> Int { let a = w.nm\n w.nm.n = a.n + 1\n w.nm.n }", "allocates"},
	{"fn p24(xs: &Array[Nm]) -> Int { if xs.first() is Some(v) { v.n } else { 0 } }", "allocates"},
	{"fn p25(n: Nm) -> Int { let mut t = 0\n let mut i = 0\n for i < 3 { t = t + take(n)\n i = i + 1 }\n t }", ""},
	{"fn p26(a: Nm) -> Int { let r = if a.n > 0 { a } else { mk() }\n r.n }", "allocates"},
	{"fn a0(n: Int) -> Int { let xs = [n, 2, 3]\n let z: [u8; 16] = [0; 16]\n xs[0] + xs[2] + takeP(Pt { x: z[15].toInt(), y: 0 }) }", ""},
	{"fn a1(p: Pt) -> Int { let ps = [p, Pt { x: 1, y: 2 }]\n takeP(ps[1]) }", ""},
	{"fn a2(n: Nm) -> Int { let xs = [n, n]\n take(xs[0]) }", "allocates"},
	{"fn s0(xs: &mut [Pt; 2]) { let t = xs[0]\n xs[0] = xs[1]\n xs[1] = t }", ""},
	{"fn s5(xs: &mut [Pt; 2], p: Pt) { xs[0] = p }", ""},
	{"fn s6(xs: &mut [Pt; 2]) { xs[0].x = xs[1].y }", ""},
	{"fn s1(b: &Bytes, sub: Bytes) -> Bool { b.startsWith(sub) }", ""},
	{"fn s2(b: &Bytes, sub: Bytes) -> Bool { b.endsWith(sub) }", ""},
	{"fn s3(b: Bytes, c: Bytes) -> usize { b.len() + c.len() }", ""},
	{"fn s4(p: &mut Pt, q: Pt) { let t = p.x\n p.x = q.x\n p.y = t }", "allocates"},
	{"fn s5(xs: &mut Array[Pt]) { if xs.get(0) is Some(v) { xs.withMut(0, (e) => { e.x = v.y }) } }", "allocates"},
	{"fn s6(w: &mut W, q: Pt) -> Int { let a = q\n let b = a\n a.x + b.y }", ""},
	{"fn s7(t: Tree) -> Int { match t { Leaf(v) -> v, Node(kids) -> { let a = kids[0]\n 0 } } }", ""},
	{"fn b0(b: &Box[Int]) -> Int { b.get() }", ""},
	{"fn b1(b: &Box[Pt]) -> Int { b.get().x }", "allocates"},
	{"fn b2(b: &Box[Nm]) -> Int { b.with((n: &Nm) => n.n) }", ""},
	{"fn b3(b: &mut Box[Pt]) -> Int { b.withMut((p: &mut Pt) => { p.x = p.x + 1\n p.x }) }", "allocates"},
	{"fn b4(b: Box[Nm]) -> Int { b.into().n }", ""},
	{"fn b5(b: Box[Pt]) -> Pt { b.into() }", ""},
	{"fn b6(b: &Box[Pt]) -> Pt { b.get() }", "allocates"},
	{"fn b11(b: &Box[Pt], k: Int) -> Int { b.with((p: &Pt) => p.x + k) }", "allocates"},
	{"fn b12(b: &mut Box[Pt], k: Int) -> Int { b.withMut((p: &mut Pt) => { p.x = k\n p.x }) }", "allocates"},
	{"fn b10(b: &Box[Float]) -> Float { b.get() + 1.0 }", ""},
	{"fn b7(n: Int) -> Int { let b = Box.new(n)\n b.into() }", "allocates"},
	{"fn b8(n: Int) -> Int { match Box.tryNew(n) { Ok(b) -> b.into(), Err(e) -> 0 } }", "allocates"},
	{"fn b9(b: &Box[Nm]) -> Int { b.with((n: &Nm) => mk().n) }", "allocates"},
	{"fn c1(n: Int) -> Int { let mut c = 0\n let f = () => { c = n }\n f()\n c }", "summary-conservative"},
	{"fn c2(n: Int) -> Bool { let f = (x: Int) => x > n\n f(3) }", ""},
	{"fn c3(xs: &mut Array[Int], k: Int) { xs[1] = xs[0]\n xs[2] = 5 }", ""},
	{"fn c4(xs: &Array[Int]) -> Int { let mut t = 0\n for x in xs { t = t + x }\n t }", ""},
	{"fn c5(n: Int) -> Int { let f = (x: Int) => x + n\n f(n + 1) }", "allocates"},
	{"fn c7(n: Int) -> Int { let f = (x: Int) => x + n\n f(n) }", "allocates"},
	{"fn d0(r: &mut Int, i: Int) { putI(r, i) }", ""},
	{"fn d1(r: &mut Int) { putI(r, 5000)\n putI(r, 7) }", ""},
	{"fn d2(f: fn(Int) -> Bool, i: Int) -> Bool { callI(f, i) }", ""},
	{"fn d3(r: &mut Int, i: Int) { fwdI(r, i)\n fwdI(r, 3000) }", ""},
	{"fn d4(r: &mut Int, xs: &mut Array[Int]) { putI(r, xs[0]) }", ""},
	{"fn d5(r: &mut Int, i: Int) { putI(r, i + 1) }", "allocates"},
	{"fn d6(r: &mut Int, i: Int) { fwdI(r, i * 2) }", "allocates"},
	{"fn d7(f: fn(Int) -> Bool, i: Int) -> Bool { callI(f, i + 1) }", "allocates"},
	{"fn d8(r: &mut Int, mut i: Int) { i = i + 1\n putI(r, i) }", "allocates"},
	{"fn d9(p: &mut Pt, i: Int) { putF(p, i.toFloat()) }", ""},
	{"fn c6(r: &mut Int, n: Int) { *r = r + n }", "allocates"},
	{"fn q0(n: Nm) -> Bool { applyGen((x: Int) => take(n) + x > 0) }", "allocates"},
	{"fn q1(n: Nm) -> Bool { applyDyn((x: Int) => take(n) + x > 0) }", "allocates"},
	{"fn q2(w: W) -> Bool { applyGen((x: Int) => w.nm.n + x > 0) }", "summary-conservative"},
	{"fn q3(w: W) -> Bool { applyGen((x: Int) => { let a = w.nm\n a.n + x > 0 }) }", "summary-conservative"},
	{"fn q4(w: &mut W) -> Bool { applyGen((x: Int) => { w.nm = Nm { name: \"b\", n: x }\n x > 0 }) }", "allocates"},
	{"fn q5(w: &mut W) -> Bool { applyDyn((x: Int) => { w.nm = Nm { name: \"b\", n: x }\n x > 0 }) }", "allocates"},
}

func TestAllocFreeSummariesCallNoAllocator(t *testing.T) {
	for _, probe := range summaryProbes {
		name, _, _ := strings.Cut(probe.src, "(")
		fn := strings.Fields(name)[len(strings.Fields(name))-1]
		t.Run(fn, func(t *testing.T) {
			t.Parallel()
			rejected, checked, holes, summary := summaryBodies(t, summaryIRPrelude+probe.src+"\n\nfn main() -> Void! {}\n")
			if rejected != "" {
				t.Fatalf("want it to check, got:\n%s", rejected)
			}
			got, ok := summary["probe/main."+fn]
			switch {
			case !ok:
				t.Fatalf("no summary for %s in %v", fn, summary)
			case probe.reject != "" && got:
				t.Fatalf("the summary calls %s allocation-free, yet it allocates", fn)
			case probe.reject == "" && !got:
				t.Fatalf("the summary says %s allocates", fn)
			case probe.reject == "" && checked < 2:
				t.Fatalf("only %d bodies were audited; the probe and a callee at least must be", checked)
			case len(holes) > 0:
				t.Fatalf("the summary calls it allocation-free, but a body allocates: %v", holes)
			}
		})
	}
}
