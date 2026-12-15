// The hook of a driver; the driver and each Waker hold a count, and wake is a no-op once it closed.
struct kgwake {
    KG_AINT refs, closed;
    // lingering counts abandoned blocking jobs; the driver cannot finish while any runs.
    KG_AINT lingering;
    val hook;
};
// root is never polled; it is the parent of every child, so a panic cancels the siblings.
typedef struct kgdriver {
    kgtask* root;
    kgexec* ex;
    val exv;
    kgwake* wake;
    int polling, closed;
    unsigned long epoch;
#ifdef KIGUMI_THREADS
    pthread_t owner;
#endif
} kgdriver;
#define KG_DRIVER_CLOSE_NS 5000000000LL
// Set inside a close: a cancelled blocking job is left to finish by itself, not joined.
static KG_TLS int g_driver_closing;
static void waker_unref(kgwake* w) {
    if (KG_DEC(w->refs) > 1) return;
    rt_release(w->hook);
    free(w);
}
#ifdef KIGUMI_THREADS
// A wake from another thread calls the host hook once the scheduler lock is released.
static void driver_note_wake(kgexec* e) {
    kgdriver* d = e->driver;
    if (!d || d->closed || pthread_equal(d->owner, pthread_self())) return;
    for (int i = 0; i < g_nwakes; i++)
        if (g_wakes[i] == d->wake) return;
    if (g_nwakes == g_capwakes) {
        g_capwakes = g_capwakes ? g_capwakes * 2 : 4;
        g_wakes = realloc(g_wakes, (size_t)g_capwakes * sizeof(kgwake*));
        if (!g_wakes) rt_fatal("out of memory");
    }
    KG_INC(d->wake->refs);
    g_wakes[g_nwakes++] = d->wake;
}
#endif
static void waker_call(kgwake* w) {
    if (!KG_ALOAD(w->closed)) rt_release(rt_callv(w->hook, 0, NULL));
}
#ifdef KIGUMI_THREADS
static void driver_wake_flush(void) {
    while (g_nwakes > 0) {
        kgwake* w = g_wakes[--g_nwakes];
        waker_call(w);
        waker_unref(w);
    }
}
#endif
static void driver_guard(kgdriver* d, const char* what) {
    if (g_cur_task) rt_panic("a driver is polled by its host loop, not by a task");
    if (d->polling) rt_panic(what);
}
val rt_executor_driver(val exv, val hook) {
    if (g_cur_task) rt_panic("`Executor.driver` cannot run inside a task");
    kgexec* e = (kgexec*)rt_deref(exv)->u.op.data;
    if (e->nlanes > 1) rt_panic("a driver needs a `currentThreadExecutor`; the tasks of a pool run on its worker threads, out of the host loop's reach");
    kgdriver* d = calloc(1, sizeof *d);
    kgwake* w = calloc(1, sizeof *w);
    kgtask* root = calloc(1, sizeof *root);
    if (!d || !w || !root) rt_fatal("out of memory");
    SCHED_LOCK();
    if (e->driving || e->driver) {
        int has = e->driver != NULL;
        SCHED_UNLOCK();
        free(d);
        free(w);
        free(root);
        rt_panic(has ? "this executor already has a driver; one driver serves a whole host loop, so share it between windows or use another executor" : "this executor is already running a task tree");
    }
    KG_ASTORE(w->refs, 1);
    w->hook = hook;
    root->ex = e;
    root->tree = root;
    root->inert = 1;
    root->state = T_SUSPENDED;
    KG_ASTORE(root->refs, 1);
    d->root = root;
    d->ex = e;
    d->exv = rt_retain(exv);
    d->wake = w;
    e->driver = d;
#ifdef KIGUMI_THREADS
    d->owner = pthread_self();
#endif
    SCHED_UNLOCK();
    return rt_opaque("Driver", d);
}
static kgdriver* driver_of(val dv) { return (kgdriver*)rt_deref(dv)->u.op.data; }
void rt_driver_spawn(val dv, val fut) {
    kgdriver* d = driver_of(dv);
    if (g_cur_task) rt_panic("a driver is polled by its host loop, not by a task");
    if (d->closed) rt_panic("this driver is closed");
    SCHED_LOCK();
    if (d->root->closing || KG_ALOAD(d->root->cancel)) {
        SCHED_UNLOCK();
        rt_panic("this driver is closing and takes no new task");
    }
    SCHED_UNLOCK();
    kgtask* t = task_admit(d->root, d->ex, fut, 0);
    task_detach(t);
}
// A child panic cancelled the root; the first fault reaches the host once every child has ended.
static const char* driver_finish(kgdriver* d) {
    kgtask* root = d->root;
    task_inherit_fault(root);
    root->state = root->ending == T_FAULTED ? T_FAULTED : T_COMPLETED;
    for (int i = 0; i < root->nkids; i++)
        if (root->kids[i]) {
            task_end(root->kids[i]);
            root->kids[i]->parent = NULL;
            task_unref(root->kids[i]);
        }
    root->nkids = 0;
    d->closed = 1;
    d->ex->driver = NULL;
    KG_ASTORE(d->wake->closed, 1);
    return root->state == T_FAULTED ? (root->fault ? root->fault : "a driver task did not finish") : NULL;
}
static void driver_raise(const char* fault) {
    static KG_TLS char msg[512];
    size_t n = 0;
    while (fault[n] && n < sizeof msg - 1) msg[n] = fault[n], n++;
    msg[n] = 0;
    rt_panic(msg);
}
static void driver_run(kgdriver* d, kgtask* t) {
    kgexec* e = d->ex;
    e->running++;
    SCHED_UNLOCK();
    sched_flush();
    task_run(t, 0);
    SCHED_LOCK();
    e->running--;
}
// 0 Ready, 1 Stalled, 2 Done.
int64_t rt_driver_poll(val dv) {
    kgdriver* d = driver_of(dv);
    driver_guard(d, "`Driver.poll` cannot be called from inside itself");
    if (d->closed) return 2;
    d->polling = 1;
    d->epoch++;
    kgexec* e = d->ex;
    kgtask* root = d->root;
    int64_t state;
    SCHED_LOCK();
    for (;;) {
        timers_fire(e);
        kgtask* t = exec_peek(e, 0);
        if (!t) {
            state = root->open_kids > 0 || KG_ALOAD(d->wake->lingering) > 0 ? 1 : 2;
            break;
        }
        if (t->ran_epoch == d->epoch) {
            state = 0;
            break;
        }
        t = exec_take(e, 0);
        t->ran_epoch = d->epoch;
        driver_run(d, t);
    }
    const char* fault = NULL;
    if (root->open_kids == 0 && KG_ALOAD(d->wake->lingering) == 0 && KG_ALOAD(root->cancel)) fault = driver_finish(d);
    SCHED_UNLOCK();
    sched_flush();
    d->polling = 0;
    if (fault) driver_raise(fault);
    return d->closed ? 2 : state;
}
int64_t rt_driver_next_deadline(val dv) {
    kgdriver* d = driver_of(dv);
    SCHED_LOCK();
    int64_t at = d->ex->ntimers ? d->ex->timers[0].at : -1;
    SCHED_UNLOCK();
    return at;
}
// Returns the tasks still running after limit ns; 0 means closed.
static int64_t driver_close_within(kgdriver* d, int64_t limit) {
    if (d->closed) return 0;
    int64_t now = rt_sys_now_ns();
    int64_t until = now < 0 || limit > INT64_MAX - now ? -1 : now + limit;
    kgexec* e = d->ex;
    kgtask* root = d->root;
    d->polling = 1;
    int prev_closing = g_driver_closing;
    g_driver_closing = 1;
    SCHED_LOCK();
    root->closing = 1;
    task_request_cancel(root);
    task_cancel_kids(root);
    while (root->open_kids > 0 || KG_ALOAD(d->wake->lingering) > 0) {
        int64_t now = rt_sys_now_ns();
        if (until >= 0 && now >= until) break;
        timers_fire(e);
        kgtask* t = exec_take(e, 0);
        if (t) {
            driver_run(d, t);
            continue;
        }
        // A job left behind frees itself without telling the executor, so it is polled for.
        int64_t wait_to = until;
        int lingering = KG_ALOAD(d->wake->lingering) > 0;
        if (lingering && now >= 0 && (until < 0 || now + 5000000 < until)) wait_to = now + 5000000;
        if (!exec_wait(e, e->external > 0 || lingering, wait_to)) break;
    }
    int64_t open = root->open_kids + KG_ALOAD(d->wake->lingering);
    const char* fault = open == 0 ? driver_finish(d) : NULL;
    SCHED_UNLOCK();
    sched_flush();
    g_driver_closing = prev_closing;
    d->polling = 0;
    if (fault) driver_raise(fault);
    return open;
}
int64_t rt_driver_close(val dv, int64_t limit) {
    kgdriver* d = driver_of(dv);
    driver_guard(d, "`Driver.close` cannot be called from inside `poll`");
    return driver_close_within(d, limit < 0 ? 0 : limit);
}
val rt_driver_waker(val dv) {
    kgdriver* d = driver_of(dv);
    KG_INC(d->wake->refs);
    return rt_opaque("Waker", d->wake);
}
void rt_waker_wake(val wv) {
    waker_call((kgwake*)rt_deref(wv)->u.op.data);
}
// A drop cannot return an error, so a close that fails here panics.
static void driver_drop(kgdriver* d) {
    int64_t open = driver_close_within(d, KG_DRIVER_CLOSE_NS);
    KG_ASTORE(d->wake->closed, 1);
    waker_unref(d->wake);
    rt_release(d->exv);
    if (open > 0) {
        SCHED_LOCK();
        d->ex->driver = NULL;
        SCHED_UNLOCK();
        free(d);
        rt_panic("a driver went out of scope with tasks that did not end after being cancelled");
    }
    task_unref(d->root);
    free(d);
}
