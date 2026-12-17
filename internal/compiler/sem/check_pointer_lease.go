package sem

import "kigumi/internal/compiler/syntax"

func (c *checker) checkPointerLease(n syntax.NodeID, fn EntityID, inst []TypeID) {
	e := &c.r.Entities[fn]
	if _, ok := c.r.leaseCallbackIndex(fn); !ok {
		return
	}
	if len(inst) == 0 {
		return
	}
	if c.r.Packages[e.Pkg].Path == "std/ffi" {
		if len(inst) < 2 {
			return
		}
		t := c.vars.resolve(inst[0])
		if t != TyPoison && t != 0 && !c.cValueScalar(t) {
			c.errAt(n, c.r.abiCode(t, cAddressLeaseType), c.r.TypeString(t), e.Name)
			return
		}
	}
	ret := c.vars.resolve(inst[len(inst)-1])
	if !c.r.leaseCarrier(ret) {
		if len(c.r.leaseInterfaces(ret)) > 0 {
			c.r.leaseReturns = append(c.r.leaseReturns, leaseReturn{c.f, n, fn, ret})
		}
		return
	}
	c.errAt(n, cCarrierLeaseEscape, e.Name, c.r.TypeString(ret))
}

func (r *Result) leaseCallbackIndex(fn EntityID) (int, bool) {
	switch r.intrinsicKey(fn, r.Fn(fn)) {
	case "std/ffi:withAddress", "std/ffi:withAddressConst":
		return 1, true
	case "std/prelude:String.withUtf8":
		return 0, true
	}
	return 0, false
}
