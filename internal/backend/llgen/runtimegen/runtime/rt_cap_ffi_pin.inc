static val cap_pin_new(val a) {
    sctrl* c = fault_tick() ? NULL : calloc(1, sizeof *c);
    if (!c) rt_panic("out of memory");
    val content = rt_deref(a);
    c->cell = rt_cell_try(rt_retain(content));
    if (!c->cell) {
        rt_release(content);
        free(c);
        rt_panic("out of memory");
    }
    c->alive = 1;
    val v = opaque_try("Shared", c);
    if (!v) {
        rt_release(c->cell);
        free(c);
        rt_panic("out of memory");
    }
    c->shared = v;
    UNWIND_PUSH(u, unwind_release_out, NULL, v, 0);
    val h = rt_int((int64_t)(intptr_t)v, 64 | 256);
    val pin = record_try_new(rt_find_type("Pin"), 1);
    if (!pin) {
        rt_release(h);
        rt_panic("out of memory");
    }
    pin->u.rec.fields[0] = h;
    UNWIND_POP(u);
    return pin;
}
static val cap_pin_ptr(val a0) {
    return rt_ptr((void*)(intptr_t)a0->u.rec.fields[0]->u.i);
}
static val cap_pin_with(val a0, val a1) {
    sctrl* c = ((val)a0->u.p)->u.op.data;
    if (c->borrow < 0) rt_panic("Pin is exclusively borrowed");
    c->borrow++;
    val arg[1] = {c->cell->u.cell.v};
    UNWIND_PUSH(u, unwind_borrow_release, c, NULL, 0);
    val r = rt_callv_lent(a1, 1, arg);
    UNWIND_POP(u);
    c->borrow--;
    return r;
}
static val cap_pin_with_mut(val a0, val a1) {
    sctrl* c = ((val)a0->u.p)->u.op.data;
    if (c->borrow != 0) rt_panic("Pin is already borrowed");
    c->borrow = -1;
    val arg[1] = {c->cell};
    UNWIND_PUSH(u, unwind_borrow_free, c, NULL, 0);
    val r = rt_callv_lent(a1, 1, arg);
    UNWIND_POP(u);
    c->borrow = 0;
    return r;
}
static val cap_pin_drop(val a0) {
    int64_t* hf = &a0->u.rec.fields[0]->u.i;
    if (*hf) {
        rt_release((val)(intptr_t)*hf);
        *hf = 0;
    }
    return rt_unit();
}
static val cap_pin_release(val a0) {
    // The caller still drops self after this primitive returns its pointer.
    rt_retain((val)(intptr_t)a0->u.rec.fields[0]->u.i);
    return rt_ptr((void*)(intptr_t)a0->u.rec.fields[0]->u.i);
}
static val cap_pin_reclaim(val a0) {
    val h = rt_int((int64_t)(intptr_t)a0->u.p, 64 | 256);
    return rt_make_record("Pin", 1, &h);
}
