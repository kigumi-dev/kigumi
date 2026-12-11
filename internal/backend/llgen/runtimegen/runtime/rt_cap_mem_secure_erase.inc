// p is volatile, so the standard forbids eliding these stores as dead
// even though nothing reads p afterward.
void rt_secure_zero(volatile unsigned char* p, int64_t n) {
    for (int64_t i = 0; i < n; i++) p[i] = 0;
}
// An Array's spare slots get the zero too, since a removed element's pointer still names its value.
// A u8 element is always a small-int immortal, so the old slots are neither read nor released.
static val cap_secure_erase(val a0) {
    if (a0->kind == K_BYTES) {
        if (a0->owned && a0->u.s.len > 0) rt_secure_zero((volatile unsigned char*)a0->u.s.data, a0->u.s.len);
        return rt_unit();
    }
#ifdef KIGUMI_FIXED_ARRAY
    if (a0->kind == K_FIXED) {
        if (a0->u.fix.el) rt_secure_zero((volatile unsigned char*)a0->u.fix.data, a0->u.fix.len * a0->u.fix.el->size);
        if (a0->u.fix.items) {
            volatile val* q = a0->u.fix.items;
            val z = rt_int(0, 8);
            for (int64_t i = 0; i < a0->u.fix.len; i++) q[i] = z;
        }
        return rt_unit();
    }
#endif
    if (!a0->u.arr.items) return rt_unit();
    val* base = a0->u.arr.items - a0->u.arr.head;
    int64_t slots = a0->u.arr.head + a0->u.arr.cap;
    val zero = rt_int(0, 8);
    volatile val* p = base;
    for (int64_t i = 0; i < slots; i++) p[i] = zero;
    return rt_unit();
}
static val cap_secure_erase_raw(val a0, val a1) {
    int64_t n = a1->u.i;
    if (n > 0) rt_secure_zero((volatile unsigned char*)a0->u.p, n);
    return rt_unit();
}
