package vm

import (
	"strings"

	"kigumi/internal/compiler/mir/instance"
	midir "kigumi/internal/compiler/mir/ir"
	opdef "kigumi/internal/compiler/mir/ops"
	"kigumi/internal/compiler/sem"
)

func (m *Machine) execArgs(fr *frame, in *midir.Inst, ic *instCode) {
	f := fr.f
	args := m.gather(fr.locals, in.Args)
	var res *obj
	switch in.Op {
	case midir.OpConst:
		res = m.constant(in)
		m.chargeMemory(res)
	case midir.OpGlobalGet:
		res = m.loadGlobal(in.Ent)
	case midir.OpGlobalSet:
		m.storeGlobal(in.Ent, args[0])
		return
	case midir.OpBoxDirect, midir.OpUnboxDirect:
		res = m.cross(fr, in, args[0])
	case midir.OpCall:
		m.siteRt = 0
		if len(in.Rt) > 0 {
			m.siteRt = sem.TypeID(m.deref(fr.locals[in.Rt[0]]).i)
		}
		m.callTicks(f, in, fr.locals)
		m.tryBare = in.DPrim == opdef.DPTryRef || in.DPrim == opdef.DPTryOpt
		prevRet := m.callRet
		if int(in.Dst) < len(f.Locals) {
			m.callRet = f.Locals[in.Dst].Type
		}
		res = m.callPlanned(in, ic, args)
		m.callRet = prevRet
		m.tryBare = false
		if m.p.ResultBoxed(f, *in) {
			m.scalarTick(res)
		}
		res = m.postCall(in.Ent, res)
	case midir.OpCallValue, midir.OpCallC:
		if f.IsDirect(in.Args[0]) {
			closure := m.closureCall(f, in)
			if closure {
				m.argTicks(f, in, args)
			}
			res = m.callDirectValue(args[0], args[1:])
			if closure {
				m.resultTick(res, args[1:])
			}
			res = m.postCall(in.Ent, res)
			break
		}
		m.argTicks(f, in, args)
		res = m.callSite(in, args)
		res = m.postCall(in.Ent, res)
	case midir.OpBuiltin:
		if in.Str == "task.close" {
			m.closeScopeAt(fr)
			res = unitObj
			break
		}
		m.site, m.siteFn = in, f
		res = m.callBuiltin(in.Str, args)
		if f.IsAddr(in.Dst) {
			m.ownRoot(fr, in.Args[0])
			if in.Str == "iter.at" {
				res = lent(res)
			}
			res = m.ownSlot(args[0], int(deref(args[1]).i), res)
		} else if elementRead(in.Str) {
			res = m.detached(f, in.Args[0], res)
		}
		m.chargeMemory(res)
	case midir.OpFutureNew:
		res = m.newFuture(args)
		m.chargeMemory(res)
	case midir.OpAwait, midir.OpCancelled, midir.OpCancelDone:
		m.abort("`await` outside an async body")
	case midir.OpFutureDone:
		return
	case midir.OpRecord:
		m.aggTicks(f, in, args, 2)
		res = mkRecord(in.Ent, args)
		if m.r.DropReadsInstance(in.Ent) {
			res.i = int64(m.siteType(fr, in, ic, f.Locals[in.Dst].Type))
		}
		m.chargeMemory(res)
		if m.opts.SecretSan {
			res = m.withTaint(res, m.joinTaint(args))
		}
	case midir.OpVariant:
		if len(args) > 0 {
			m.aggTicks(f, in, args, 2)
		}
		res = mkVariant(in.Ent, args)
		m.chargeMemory(res)
		if m.opts.SecretSan {
			res = m.withTaint(res, m.joinTaint(args))
		}
	case midir.OpFieldMove:
		res = m.fieldMove(args[0], in.Index)
	case midir.OpSetField:
		m.storeTick(f, in, in.Args[1], args[1])
		r := m.deref(m.ownDirect(fr, in.Args[0], args[0]))
		old := r.fields[in.Index]
		r.fields[in.Index] = args[1]
		m.joinWrite(r, args[1])
		if !m.borrowField(r, in.Index) {
			m.dropChecked(fr, old)
		}
		return
	case midir.OpArray:
		if m.r.IsFixedArray(f.Locals[in.Dst].Type) {
			m.aggTicks(f, in, args, 1)
			res = m.pack(mkFixed(args))
		} else {
			m.aggTicks(f, in, args, min(2, 1+len(args)))
			res = mkArray(args)
		}
		m.chargeMemory(res)
		if m.opts.SecretSan {
			res = m.withTaint(res, m.joinTaint(args))
		}
	case midir.OpSetIndex:
		m.inflateView(f, in, args[0])
		m.storeTick(f, in, in.Args[2], args[2])
		m.dropChecked(fr, m.setIndex(m.ownDirect(fr, in.Args[0], args[0]), args[1], args[2]))
		return
	case midir.OpIsType:
		v := m.deref(args[0])
		test, pat := m.typeTestOf(in, ic), sem.TypeID(0)
		if test == instance.TestExact {
			pat = m.siteType(fr, in, ic, in.Type)
		}
		res = m.tagTest(args[0], v.k == kBox && m.holdsTest(test, in.Ent, pat, v.dynType()))
	case midir.OpUnbox:
		v := args[0]
		if v.k == kBox {
			v = m.deriveTaint(retain(v.inner), m.chainLabel(v))
		}
		res = v
	case midir.OpBox:
		v := args[0]
		if v.k != kBox {
			b := newObj(kBox)
			b.i, b.inner = int64(m.siteType(fr, in, ic, in.Type)), v
			m.chargeMemory(b)
			v = m.withTaint(b, m.taintOf(args[0]))
		}
		res = v
	case midir.OpLendBox:
		res = &obj{k: kBox, rc: -1, i: int64(m.siteType(fr, in, ic, in.Type)), inner: m.deref(args[0]), b: true}
		if args[0].k == kCell {
			res.fields = []*obj{args[0]}
		}
	case midir.OpClosure, midir.OpFnItem, midir.OpBind, midir.OpCFnPtr:
		if len(args) > 0 && (in.Op == midir.OpBind || in.Op == midir.OpClosure && in.Str == "method") {
			m.tick(bindAllocs)
		}
		res = m.closure(in, ic, args)
		m.chargeMemory(res)
	case midir.OpLoadBox:
		res = m.copy(deref(args[0]))
		m.chargeMemory(res)
	case midir.OpStoreBack:
		m.overwrite(args[0], args[1])
		return
	case midir.OpNewCell:
		if f.IsAddr(in.Dst) {
			res = args[0]
			break
		}
		res = mkCell(args[0])
		res.b = in.Lent
		m.chargeMemory(res)
	case midir.OpCellTake:
		if f.IsAddr(in.Args[0]) {
			res = m.copy(args[0])
			m.chargeMemory(res)
			break
		}
		res = args[0].inner
		args[0].inner = nil
	case midir.OpCellSet:
		if f.IsAddr(in.Args[0]) {
			m.overwrite(args[0], args[1])
			m.release(args[1])
			return
		}
		m.storeTick(f, in, in.Args[1], args[1])
		old := args[0].inner
		args[0].inner = args[1]
		m.dropChecked(fr, old)
		return
	case midir.OpInterp:
		var sb strings.Builder
		ai := 0
		for _, piece := range in.Strs {
			if piece == "" {
				m.displayInto(&sb, args[ai])
				ai++
				continue
			}
			sb.WriteString(piece)
		}
		m.tick(1)
		res = mkStr([]byte(sb.String()))
		m.chargeMemory(res)
		res = m.labelResult(resultDeep, nil, args, res)
	case midir.OpShell:
		if m.opts.SecretSan {
			m.checkHostIO(args, "shell")
		}
		res = m.shellPlan(in, args)
	case midir.OpPanic:
		m.abort(in.Str)
	default:
		panic(&Unsupported{What: in.Op.String()})
	}
	fr.locals[in.Dst] = res
}
