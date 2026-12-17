#include "rt_core.c"
#include <stdio.h>

static int failures;
#define CHECK(cond) do { if (!(cond)) { fprintf(stderr, "FAIL %d: %s\n", __LINE__, #cond); failures++; } } while (0)
#ifdef KIGUMI_RC_CHECK
#define LIVE_COUNT g_live_objs
#else
#define LIVE_COUNT g_general.live
#endif
static int dropped;
static val drop_count(val env, val args) {
    (void)env;
    (void)args;
    dropped++;
    return rt_unit();
}
static val drop_panic(val env, val args) {
    drop_count(env, args);
    rt_panic("drop refused");
    return rt_unit();
}
static rt_type normal_type = {.name = "NormalDrop", .kind = 1, .drop = (void*)drop_count};
static rt_type panic_type = {.name = "PanicDrop", .kind = 1, .drop = (void*)drop_panic};
static rt_vdesc some_desc = {.name = "Some"}, none_desc = {.name = "None"};

static void release_value(val v) { rt_release(v); }

static void test_receiver_drop_finishes_children(void) {
    int64_t live = LIVE_COUNT;
    int before = dropped;
    val tx = rt_channel_open(2);
    val rx = rt_channel_receiver(tx);
    kg_chan* c = chan_of(tx);
    CHECK(chan_reserve_locked(c) == CHAN_STORED);
    chan_put_locked(c, rt_record(&panic_type, 0, NULL));
    chan_put_locked(c, rt_record(&normal_type, 0, NULL));
    CHECK(contained(release_value, rx) == 0);
    CHECK(dropped == before + 2);
    CHECK(c->receiver_gone && c->len == 0);
    rt_release(tx);
    CHECK(LIVE_COUNT == live);
}

static void test_shared_drop_finishes_control(void) {
    int64_t live = LIVE_COUNT;
    int before = dropped;
    sctrl* c = calloc(1, sizeof *c);
    c->cell = rt_cell(rt_array(2, (val[]){rt_record(&normal_type, 0, NULL), rt_record(&panic_type, 0, NULL)}));
    c->alive = 1;
    c->weak = 1;
    val shared = rt_opaque("Shared", c);
    c->shared = shared;
    val weak = rt_opaque("Weak", c);
    CHECK(contained(release_value, shared) == 0);
    CHECK(dropped == before + 2);
    CHECK(!c->alive && !c->draining && !c->cell);
    rt_release(weak);
    CHECK(LIVE_COUNT == live);
}

static void test_mutex_drop_finishes_children(void) {
    int64_t live = LIVE_COUNT;
    int before = dropped;
    kg_mutex* m = calloc(1, sizeof *m);
    pthread_mutex_init(&m->mu, NULL);
    m->cell = rt_cell(rt_array(2, (val[]){rt_record(&normal_type, 0, NULL), rt_record(&panic_type, 0, NULL)}));
    CHECK(contained(release_value, rt_opaque("Mutex", m)) == 0);
    CHECK(dropped == before + 2);
    CHECK(LIVE_COUNT == live);
}

static val change_pointer(val env, val args) {
    (void)env;
    *(void**)args->u.arr.items[0]->u.p = (void*)(uintptr_t)73;
    return rt_unit();
}
static void test_pointer_lease_preserves_copy(void) {
    int64_t live = LIVE_COUNT;
    val p = rt_ptr((void*)(uintptr_t)42);
    val saved = rt_copy(p);
    val cell = rt_cell(p);
    val callback = rt_closure(change_pointer, 0, NULL);
    rt_release(with_address(cell, p, callback));
    CHECK(rt_deref(cell)->u.p == (void*)(uintptr_t)73);
    CHECK(saved->u.p == (void*)(uintptr_t)42);
    rt_release(callback);
    rt_release(saved);
    rt_release(cell);
    CHECK(LIVE_COUNT == live);
}

static void poll_receive(val wait) { rt_release(poll_chan_wait(wait->u.op.data)); }
static void test_ready_allocation_releases_scheduler(int fail_at) {
    int64_t live = LIVE_COUNT;
    val tx = rt_channel_open(1);
    val rx = rt_channel_receiver(tx);
    kg_chan* c = chan_of(tx);
    CHECK(chan_reserve_locked(c) == CHAN_STORED);
    chan_put_locked(c, rt_int(1LL << 40, 64));
    val wait = rt_channel_recv_wait(rx);
    kgtask current = {.refs = 1, .closing = 1};
    g_cur_task = &current;
    g_fault_at = fail_at;
    g_fault_n = 0;
    CHECK(contained(poll_receive, wait) == 0);
    g_fault_at = 0;
    g_cur_task = NULL;
    int locked = pthread_mutex_trylock(&g_sched);
    CHECK(locked == 0);
    pthread_mutex_unlock(&g_sched);
    rt_release(wait);
    rt_release(rx);
    rt_release(tx);
    CHECK(LIVE_COUNT == live);
}

int main(void) {
    V_Some = &some_desc;
    V_None = &none_desc;
    test_receiver_drop_finishes_children();
    test_shared_drop_finishes_control();
    test_mutex_drop_finishes_children();
    test_pointer_lease_preserves_copy();
    test_ready_allocation_releases_scheduler(1);
    test_ready_allocation_releases_scheduler(2);
    if (failures) return 1;
    puts("ok");
    return 0;
}
