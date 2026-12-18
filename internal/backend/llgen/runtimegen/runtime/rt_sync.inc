// kg_mutex is a sync.Mutex's state, shared by every copy of the handle; cell is lent as `&mut T` to the closure holding the lock.
// owner is the holding thread's g_mutex_tag; only that thread stores its own tag, so reading it back means this thread holds the lock.
typedef struct kg_mutex {
#ifdef KIGUMI_THREADS
    pthread_mutex_t mu;
    _Atomic(void*) owner;
#else
    void* owner;
#endif
    val cell;
} kg_mutex;
static KG_TLS char g_mutex_tag;
#ifdef KIGUMI_THREADS
#define MUTEX_OWNER(m) atomic_load_explicit(&(m)->owner, memory_order_relaxed)
#define MUTEX_SET_OWNER(m, o) atomic_store_explicit(&(m)->owner, (o), memory_order_relaxed)
#else
#define MUTEX_OWNER(m) ((m)->owner)
#define MUTEX_SET_OWNER(m, o) ((m)->owner = (o))
#endif
static val sync_mutex_try_new(val v) {
    kg_mutex* m = fault_tick() ? NULL : calloc(1, sizeof *m);
    if (!m) return alloc_error();
    val cell = rt_cell_try(rt_retain(v));
    if (!cell) {
        rt_release(v);
        free(m);
        return alloc_error();
    }
    m->cell = cell;
    val h = opaque_try("Mutex", m);
    if (!h) {
        rt_release(cell);
        free(m);
        return alloc_error();
    }
#ifdef KIGUMI_THREADS
    pthread_mutex_init(&m->mu, NULL);
#endif
    return try_ok(h);
}
static void mutex_unlock(kg_mutex* m) {
    MUTEX_SET_OWNER(m, NULL);
#ifdef KIGUMI_THREADS
    pthread_mutex_unlock(&m->mu);
#endif
}
#ifdef KG_CATCH
static void unwind_mutex_unlock(kg_unwind* u) {
    mutex_unlock((kg_mutex*)u->p);
}
#endif
static kg_mutex* mutex_enter(val h) {
    kg_mutex* m = h->u.op.data;
    if (MUTEX_OWNER(m) == &g_mutex_tag) rt_panic("sync.Mutex is not reentrant: this thread already holds the lock");
    return m;
}
// Runs f on the locked state and unlocks it, also when f panics.
static val mutex_run(kg_mutex* m, val f) {
    MUTEX_SET_OWNER(m, &g_mutex_tag);
    val arg[1] = {m->cell};
    UNWIND_PUSH(u, unwind_mutex_unlock, m, NULL, 0);
    val r = rt_callv_lent(f, 1, arg);
    UNWIND_POP(u);
    mutex_unlock(m);
    return r;
}
static val sync_mutex_with_lock_if_available(val h, val f) {
    kg_mutex* m = mutex_enter(h);
#ifdef KIGUMI_THREADS
    if (pthread_mutex_trylock(&m->mu)) return rt_none();
#endif
    return rt_some(mutex_run(m, f));
}
static val sync_mutex_with_lock(val h, val f) {
    kg_mutex* m = mutex_enter(h);
#ifdef KIGUMI_THREADS
    kg_stack_check();
    pthread_mutex_lock(&m->mu);
#endif
    return mutex_run(m, f);
}
static val sync_mutex_replace(val h, val v) {
    kg_mutex* m = mutex_enter(h);
#ifdef KIGUMI_THREADS
    kg_stack_check();
    pthread_mutex_lock(&m->mu);
#endif
    val old = m->cell->u.cell.v;
    m->cell->u.cell.v = rt_retain(v);
    mutex_unlock(m);
    return old;
}
// The drain releases the cell as the handle's child slot, so closing only frees the lock state.
static void sync_mutex_close(kg_mutex* m) {
#ifdef KIGUMI_THREADS
    pthread_mutex_destroy(&m->mu);
#endif
    free(m);
}
