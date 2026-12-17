package sem_test

import (
	"testing"

	"kigumi/internal/compiler/sem"
)

const countedSrc = `
import {Box} from std/alloc

type Bag = { items: Array[String], cell: Box[Int] }
type Point = { x: Int, y: Int }
type Named = { at: Point, label: String }
type Held = Has(s: String) | Gone
type Res = resource { id: Int }
type Slot = { o: String? }
let p = Point { x: 1, y: 2 }
`

func TestCountedAggTakesOptionAndResultOfReferences(t *testing.T) {
	t.Parallel()
	res := checkRepr(t, countedSrc)
	tt := res.Types
	alloc := res.PackageMember(res.PackageByPath("std/prelude"), "AllocError")
	if alloc == 0 {
		t.Fatal("no AllocError in std/prelude")
	}
	allocErr := tt.Named(alloc, nil)
	bag := res.PackageMember(res.PackageByPath("main"), "Bag")
	strs, cell := fieldType(t, res, bag, "items"), fieldType(t, res, bag, "cell")
	for name, ty := range map[string]sem.TypeID{
		"String?":                      tt.Option(sem.TyString),
		"Bytes?":                       tt.Option(sem.TyBytes),
		"Result[String, AllocError]":   tt.Result(sem.TyString, allocErr),
		"Result[Int, String]":          tt.Result(sem.TyI64, sem.TyString),
		"Array[String]?":               tt.Option(strs),
		"Result[Box[Int], AllocError]": tt.Result(cell, allocErr),
		"Named?":                       tt.Option(mainType(t, res, "Named")),
		"Held?":                        tt.Option(mainType(t, res, "Held")),
		"String??":                     tt.Option(tt.Option(sem.TyString)),
		"Result[String?, AllocError]":  tt.Result(tt.Option(sem.TyString), allocErr),
	} {
		if !res.DirectAgg(ty) || !res.CountedAgg(ty) {
			t.Errorf("%s: direct %v, counted %v; want an inline value holding its references", name, res.DirectAgg(ty), res.CountedAgg(ty))
		}
	}
}

func TestCountedAggLeavesOtherShapesAlone(t *testing.T) {
	t.Parallel()
	res := checkRepr(t, countedSrc)
	tt := res.Types
	for name, ty := range map[string]sem.TypeID{
		"Int?":               tt.Option(sem.TyI64),
		"Point?":             tt.Option(mainType(t, res, "Point")),
		"Result[Int, Point]": tt.Result(sem.TyI64, mainType(t, res, "Point")),
	} {
		if !res.DirectAgg(ty) || res.CountedAgg(ty) {
			t.Errorf("%s: direct %v, counted %v; want a direct value with no counts", name, res.DirectAgg(ty), res.CountedAgg(ty))
		}
	}
	for name, ty := range map[string]sem.TypeID{
		"Held": mainType(t, res, "Held"),
		"Slot": mainType(t, res, "Slot"),
		"Res?": tt.Option(mainType(t, res, "Res")),
	} {
		if res.DirectAgg(ty) {
			t.Errorf("%s is direct; only Option and Result hold a reference inline, and never a resource", name)
		}
	}
	if res.CountFree(tt.Option(sem.TyString)) || !res.CountFree(tt.Option(sem.TyI64)) {
		t.Error("a counted value is not count-free, and a direct Int? is")
	}
}

func TestCountedAggTakesArraysOfReferences(t *testing.T) {
	t.Parallel()
	res := checkRepr(t, countedSrc)
	tt := res.Types
	fixed := res.LangItem("FixedArray")
	mk := func(elem sem.TypeID, n int64) sem.TypeID {
		return tt.Named(fixed, []sem.TypeID{elem, tt.ConstVal(n, sem.TyUsize)})
	}
	for name, ty := range map[string]sem.TypeID{
		"[String; 3]":         mk(sem.TyString, 3),
		"[String?; 2]":        mk(tt.Option(sem.TyString), 2),
		"[[String; 2]; 2]":    mk(mk(sem.TyString, 2), 2),
		"[Bag; 4]":            mk(mainType(t, res, "Bag"), 4),
		"[Named; 2]":          mk(mainType(t, res, "Named"), 2),
		"[String; 100000000]": mk(sem.TyString, 100000000),
	} {
		if !res.DirectAgg(ty) || !res.CountedAgg(ty) {
			t.Errorf("%s: direct %v, counted %v; want an inline array of references", name, res.DirectAgg(ty), res.CountedAgg(ty))
		}
	}
	for name, ty := range map[string]sem.TypeID{
		"[Int; 3]":      mk(sem.TyI64, 3),
		"[Point; 2]":    mk(mainType(t, res, "Point"), 2),
		"[Res; 2]":      mk(mainType(t, res, "Res"), 2),
		"[Int?; 2]":     mk(tt.Option(sem.TyI64), 2),
		"[[Int; 2]; 2]": mk(mk(sem.TyI64, 2), 2),
	} {
		if res.CountedAgg(ty) {
			t.Errorf("%s holds no counted reference", name)
		}
	}
	if res.RefCopyAllocates(mk(sem.TyString, 3)) || res.RefCopyAllocates(mk(sem.TyI64, 3)) {
		t.Error("copying an inline array of Strings or scalars takes no allocation")
	}
	if !res.RefCopyAllocates(mk(mainType(t, res, "Bag"), 2)) {
		t.Error("copying an array of boxed records copies each record")
	}
}
