#ifdef KIGUMI_EXPORT_FRAME
// llgen's inline wrapper touches rt_foreign as an i32; it is thread-local only when the runtime has threads.
KG_HIDDEN KG_TLS int rt_foreign;
static int foreign_live(void) {
    return rt_foreign != 0;
}
int rt_foreign_enter(void) {
    int base = rt_foreign;
    rt_foreign = base + 1;
    return base;
}
void rt_foreign_leave(int base) {
    rt_foreign = base;
}
static void foreign_abort(const char* msg) {
    write_line(2, "panic: ", 7, msg, strlen(msg));
    rt_sys_abort();
    for (;;) __builtin_trap();
}
#endif
// Nanoseconds when rt_sys_yield sleeps; a plain spin counts one per turn, so without a clock this is a spin count.
#define ONCE_WAIT_NS 10000000000LL
// The init thread's own exports (a fatal message written through a hosted rt_sys_write) must not wait for it.
int rt_once_begin(kg_once* once) {
    int expect = 0;
    if (__atomic_compare_exchange_n(&once->state, &expect, 1, 0, __ATOMIC_ACQ_REL, __ATOMIC_ACQUIRE)) {
        __atomic_store_n(&once->owner, (uintptr_t)rt_sys_thread_id(), __ATOMIC_RELAXED);
        return 1;
    }
    uintptr_t self = (uintptr_t)rt_sys_thread_id();
    if (self && __atomic_load_n(&once->owner, __ATOMIC_RELAXED) == self) return 0;
    int64_t waited = 0;
    while (__atomic_load_n(&once->state, __ATOMIC_ACQUIRE) != 2) {
        int64_t slept = rt_sys_yield();
        waited += slept > 0 ? slept : 1;
        if (waited > ONCE_WAIT_NS) {
            static const char msg[] = "kigumi: runtime init did not finish; a re-entrant call during init needs rt_sys_thread_id\n";
            rt_sys_write(2, msg, sizeof msg - 1);
            rt_sys_abort();
            for (;;) __builtin_trap();
        }
    }
    return 0;
}
void rt_once_end(kg_once* once) {
    __atomic_store_n(&once->owner, 0, __ATOMIC_RELAXED);
    __atomic_store_n(&once->state, 2, __ATOMIC_RELEASE);
}
