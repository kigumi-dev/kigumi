// Unit tests for the C runtime's contracts, compiled against rt_core.c itself so the
// static helpers are reachable. Run by TestRuntimeCUnitContracts in the driver package,
// once as a plain build and once with KIGUMI_FAIL_ALLOC_AT=1 for the allocator refusal.
#include "rt_core.c"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static int failures;

#define CHECK(cond)                                                       \
    do {                                                                  \
        if (!(cond)) {                                                    \
            fprintf(stderr, "FAIL %d: %s\n", __LINE__, #cond);            \
            failures++;                                                   \
        }                                                                 \
    } while (0)

// The RC checker owns leak accounting when it is on; it may keep bookkeeping objects that the
// exact live counter sees, so only a plain build asserts the counter returns to its baseline.
#ifdef KIGUMI_RC_CHECK
#define CHECK_LIVE(live) ((void)(live))
#else
#define CHECK_LIVE(live) CHECK(g_general.live == (live))
#endif

// A data record with a drop hook: releasing it must run the hook exactly once.
static int g_dropped;
static val drop_hook(val env, val args) {
    (void)env;
    (void)args;
    g_dropped++;
    return rt_unit();
}

static rt_type dropped_type = {.name = "DropProbe", .kind = 1, .drop = (void*)drop_hook};

// Values own their children: releasing the array releases the boxed int and the string,
// and a copy is a new array whose elements are themselves copied.
static void test_value_and_copy(void) {
    int64_t live = g_general.live;
    val item = rt_array(1, (val[]){rt_int(1LL << 40, 0)});
    val outer = rt_array(1, (val[]){item});
    CHECK(outer->kind == K_ARRAY && outer->u.arr.len == 1);
    CHECK(outer->u.arr.items[0] == item);

    val copied = rt_copy(outer);
    CHECK(copied != outer);
    CHECK(copied->u.arr.len == 1);
    CHECK(copied->u.arr.items[0] != item);
    CHECK(copied->u.arr.items[0]->u.arr.items[0]->u.i == (1LL << 40));

    rt_release(copied);
    rt_release(outer);
    CHECK_LIVE(live);
}

// A frame cell is immortal: retain and release through an alias leave its content alone, and only the owner's drop
// (rt_drop, rt_release_outer) releases it; a lent cell's drop never does.
static void test_frame_cell_owner_drop(void) {
    int64_t live = g_general.live;
    struct obj slot;
    val item = rt_array(0, NULL);
    rt_cell_init(&slot, item, 0);
    val alias = rt_cellget(&slot);
    rt_release(rt_retain(&slot));
    rt_release(alias);
    CHECK(slot.u.cell.v == item && item->rc == 1);
    rt_drop(&slot);
    CHECK(slot.u.cell.v == NULL);
    CHECK_LIVE(live);

    item = rt_array(0, NULL);
    rt_cell_init(&slot, item, 0);
    CHECK(rt_release_outer(&slot) == 0 && slot.u.cell.v == NULL);
    CHECK_LIVE(live);

    item = rt_array(0, NULL);
    rt_cell_init(&slot, item, 1);
    rt_drop(&slot);
    CHECK(slot.u.cell.v == item && item->rc == 1);
    rt_release(item);
    CHECK_LIVE(live);
}

static void test_drop_hook(void) {
    int64_t live = g_general.live;
    val record = rt_record(&dropped_type, 0, NULL);
    CHECK(g_dropped == 0);
    rt_release(record);
    CHECK(g_dropped == 1);
    CHECK_LIVE(live);
}

static void boom(val unused) {
    (void)unused;
    rt_panic("boom");
}

// A contained panic leaves no allocation or backward reference behind.
static rt_type borrow_field_type = {.name = "BorrowField", .kind = 1, .borrow_fields = 1};
static val g_borrow_child;

static void drop_borrow_record(val unused) {
    (void)unused;
    val fields[1] = {g_borrow_child};
    rt_release(rt_record(&borrow_field_type, 1, fields));
}

// The field is a borrow: the record never owns its referent, so a drop under a catch (which scans
// children for user code) must not read a referent that is already gone.
static void test_borrow_field_drop(void) {
    int64_t live = g_general.live;
    g_borrow_child = rt_int(1LL << 40, 0);
    rt_release(g_borrow_child);
    CHECK(contained(drop_borrow_record, NULL) == 1);
    CHECK_LIVE(live);
}

static void test_unwind(void) {
    int64_t live = g_general.live;
    CHECK(contained(boom, NULL) == 0);
    CHECK_LIVE(live);
}

static void allocate_int(val unused) {
    (void)unused;
    rt_release(rt_int(1LL << 40, 0));
}

// Runs first in the allocfail process: the fault tick must turn the first value
// allocation into the out-of-memory panic, which contained turns into a failure report.
static void test_alloc_failure(void) {
    int64_t live = g_general.live;
    CHECK(contained(allocate_int, NULL) == 0);
    CHECK_LIVE(live);
}

static rt_vdesc probe_variant = {.name = "Probe"};

static void build_record(val field) {
    rt_release(rt_record(&dropped_type, 1, (val[]){field}));
}
static void build_record_borrowed(val field) {
    rt_release(rt_record_borrowed(&dropped_type, 1, (val[]){field}));
}
static void build_array(val unused) {
    (void)unused;
    rt_release(rt_array(1, (val[]){NULL}));
}
static void build_variant(val unused) {
    (void)unused;
    rt_release(rt_variant(&probe_variant, 1, (val[]){NULL}));
}

// Fault tick on the second allocation, the element storage: the header is discarded and an owning
// record releases its field; counts end level.
static void test_constructor_storage_failure(void) {
    void (*builders[])(val) = {build_record, build_array, build_variant, build_record_borrowed};
    for (int k = 0; k < 4; k++) {
        val field = k == 0 || k == 3 ? rt_int(1LL << 40, 0) : NULL;
        g_fault_n = 0;
        int64_t live = g_general.live - (field ? 1 : 0);
#ifdef KIGUMI_RC_CHECK
        long objs = g_live_objs - (field ? 1 : 0);
#endif
        CHECK(contained(builders[k], field) == 0);
        if (k == 3) rt_release(field);
        CHECK_LIVE(live);
#ifdef KIGUMI_RC_CHECK
        CHECK(g_live_objs == objs);
#endif
    }
}


static val int_slot_box(const void* slot) {
    return rt_int(*(const int64_t*)slot, 64);
}
static void int_slot_store(void* slot, val v) {
    *(int64_t*)slot = rt_int_val(v);
    rt_release(v);
}
static const rt_felem int_elem = {.size = 8, .box = int_slot_box, .store = int_slot_store};

static val raw_ints(int64_t n) {
    val a = rt_fixed_raw(&int_elem, n);
    for (int64_t i = 0; i < n; i++) ((int64_t*)rt_fixed_data(a))[i] = 100 + i;
    return a;
}

// A raw payload is read as vals only when erased code asks, then the bytes go stale and the vals are the array.
static void test_fixed_raw_and_inflate(void) {
    int64_t live = g_general.live;
    val a = raw_ints(3);
    CHECK(a->kind == K_FIXED && a->u.fix.len == 3 && rt_fixed_data(a) != NULL);
    val copy = rt_copy(a);
    CHECK(copy != a && rt_fixed_data(copy) != NULL && ((int64_t*)rt_fixed_data(copy))[2] == 102);
    val x = rt_index(a, rt_int(1, 64), "t");
    CHECK(rt_int_val(x) == 101 && rt_fixed_data(a) == NULL);
    rt_release(x);
    rt_setindex(a, rt_int(2, 64), rt_int(7, 64), "t");
    val moved = rt_copy(a);
    CHECK(moved->kind == K_FIXED && rt_fixed_data(moved) == NULL && rt_int_val(moved->u.fix.items[2]) == 7);
    CHECK(rt_int_val(copy->u.fix.el->box((int64_t*)rt_fixed_data(copy) + 2)) == 102);
    CHECK(rt_iter_count(a) == 3 && rt_int_val(rt_fixed_iter_at(a, 0, 1)) == 100);
    rt_release(moved);
    rt_release(copy);
    rt_release(a);
    CHECK_LIVE(live);
#ifdef KIGUMI_RC_CHECK
    CHECK(g_live_kinds[K_FIXED] == 0);
#endif
}

// rt_fixed_set reaches a raw payload through its vals, and a cell around the array.
static void test_fixed_set(void) {
    int64_t live = g_general.live;
    val a = raw_ints(3);
    val cell = rt_cell(rt_retain(a));
    rt_fixed_set(cell, 1, rt_int(55, 64));
    CHECK(rt_fixed_data(a) == NULL && rt_int_val(a->u.fix.items[1]) == 55 && rt_int_val(a->u.fix.items[0]) == 100);
    rt_release(cell);
    rt_release(a);
    CHECK_LIVE(live);
}

static void test_fixed_empty_raw(void) {
    int64_t live = g_general.live;
    val a = rt_fixed_raw(&int_elem, 0);
    val b = rt_copy(a);
    CHECK(rt_iter_count(b) == 0 && rt_fixed_data(b) != NULL);
    rt_release(a);
    rt_release(b);
    CHECK_LIVE(live);
}

// A vals array that a panic cut short holds only the elements built so far.
static void test_fixed_partial_release(void) {
    int64_t live = g_general.live;
    val a = fixed_new(NULL, 4);
    a->u.fix.items[a->u.fix.len++] = rt_array(1, (val[]){rt_int(1LL << 40, 0)});
    a->u.fix.items[a->u.fix.len++] = rt_int(2LL << 40, 0);
    rt_release(a);
    CHECK_LIVE(live);
    val whole = rt_fixed(2, (val[]){rt_array(0, NULL), rt_array(0, NULL)});
    val copied = rt_copy(whole);
    CHECK(copied->u.fix.items[0] != whole->u.fix.items[0]);
    rt_release(copied);
    rt_release(whole);
    CHECK_LIVE(live);
}

static void build_fixed_vals(val item) {
    rt_release(rt_fixed(1, (val[]){item}));
}

// Fault tick on the second allocation, the one object that holds header and slots; the element it was handed is released.
static void test_fixed_alloc_failure(void) {
    int64_t live = g_general.live;
    val item = rt_int(1LL << 40, 0);
    CHECK(contained(build_fixed_vals, item) == 0);
    CHECK_LIVE(live);
}

static void inflate_first(val a) {
    rt_release(rt_index(a, rt_int(0, 64), "t"));
}

// Refusing the holder, its store or any one box frees what the inflate built and leaves the array raw.
static void test_fixed_inflate_failure(int64_t n) {
#ifdef KIGUMI_RC_CHECK
    long objs = g_live_objs;
#endif
    int64_t live = g_general.live;
    val a = rt_fixed_raw(&int_elem, n);
    for (int64_t i = 0; i < n; i++) ((int64_t*)rt_fixed_data(a))[i] = (1LL << 40) + i;
    CHECK(contained(inflate_first, a) == 0 || n == 0);
    CHECK(n == 0 || rt_fixed_data(a) != NULL);
    rt_release(a);
#ifdef KIGUMI_RC_CHECK
    CHECK(g_live_objs == objs);
    CHECK(g_live_kinds[K_FIXED] == 0);
#else
    CHECK(g_general.live == live);
#endif
}

static val g_test_block, g_test_index, g_test_value;

static void block_get_test(val unused) {
    (void)unused;
    val args[2] = {g_test_block, g_test_index};
    rt_release(rt_std_id(OP_BLOCK_GET, 2, args));
}

static void block_set_test(val unused) {
    (void)unused;
    val args[3] = {g_test_block, g_test_index, g_test_value};
    rt_release(rt_std_id(OP_BLOCK_SET, 3, args));
}

// A 64-bit Block index must be bounds-checked before narrowing to size_t, even on 32-bit targets.
static void test_block_bounds(void) {
    int64_t live = g_general.live;
    g_test_block = block_try_new(4);
    CHECK(g_test_block != NULL && ((rt_block*)g_test_block->u.op.data)->len == 4);
    g_test_index = rt_int(1LL << 32, 64 | 256);
    g_test_value = rt_int(7, 64);
    CHECK(contained(block_get_test, NULL) == 0);
    CHECK(contained(block_set_test, NULL) == 0);
    val idx = rt_int(3, 64 | 256);
    val args[2] = {g_test_block, idx};
    val got = rt_std_id(OP_BLOCK_GET, 2, args);
    CHECK(got->u.i == 0);
    rt_release(got);
    rt_release(idx);
    rt_release(g_test_value);
    rt_release(g_test_index);
    rt_release(g_test_block);
    g_test_block = g_test_index = g_test_value = NULL;
    CHECK_LIVE(live);
}

static rt_type range_probe_type = {.name = "RangeProbe", .kind = 1};

// Incrementing an unsigned range past INT64_MAX wraps in 64-bit two's complement rather than signed-overflowing.
static void test_iter_unsigned_range_wrap(void) {
    int64_t live = g_general.live;
    val fields[3] = {rt_int(INT64_MAX, 64 | 256), rt_int(INT64_MAX, 64 | 256), rt_int(1, 64 | 256)};
    val it = rt_record(&range_probe_type, 3, fields);
    val v = rt_iter_at(it, 1, 0);
    CHECK(v->u.i == INT64_MIN);
    rt_release(v);
    CHECK(rt_iter_at_int(it, 1) == INT64_MIN);
    rt_release(it);
    CHECK_LIVE(live);
}

static val generate_panic_at_1024(val env, val args) {
    (void)env;
    int64_t i = rt_deref(args->u.arr.items[0])->u.i;
    if (i >= 1024) rt_panic("generate stop");
    return rt_int(i, 64);
}

static val g_generate_closure, g_generate_count;

static void run_fixed_generate(val unused) {
    (void)unused;
    val args[2] = {g_generate_closure, g_generate_count};
    rt_release(rt_std_id(OP_FIXED_GENERATE, 2, args));
}

// A panic from the generate callback must release the fresh index argument at or above the interned threshold.
static void test_fixed_generate_panic_release(void) {
    int64_t live = g_general.live;
    g_generate_closure = rt_closure(generate_panic_at_1024, 0, NULL);
    rt_closure_lent(g_generate_closure, (int)(1u << 31));
    g_generate_count = rt_int(2000, 64);
    CHECK(contained(run_fixed_generate, NULL) == 0);
    rt_release(g_generate_closure);
    rt_release(g_generate_count);
    g_generate_closure = g_generate_count = NULL;
    CHECK_LIVE(live);
}

#if !defined(KIGUMI_FREESTANDING) && defined(KIGUMI_CAP_TASK_BLOCKING_POOL)
// A capacity above INT_MAX stays 64-bit instead of truncating through int and refusing every admission.
static void test_blocking_pool_capacity64(void) {
    int64_t live = g_general.live;
    val cap = rt_int((int64_t)1 << 32, 64 | 256);
    val poolv = cap_blocking_pool_new(cap);
    rt_release(cap);
    blocking_pool* p = poolv->u.op.data;
    CHECK(p->capacity == ((int64_t)1 << 32));
    KG_ASTORE(p->in_flight, (int64_t)1 << 31);
    CHECK(blocking_reserve(p));
    CHECK(KG_ALOAD(p->in_flight) == ((int64_t)1 << 31) + 1);
    val zeroCap = rt_int(0, 64 | 256);
    val zero = cap_blocking_pool_new(zeroCap);
    rt_release(zeroCap);
    CHECK(!blocking_reserve(zero->u.op.data));
    rt_release(zero);
    rt_release(poolv);
    CHECK_LIVE(live);
}
#endif

int main(int argc, char** argv) {
    if (argc > 1 && strcmp(argv[1], "allocfail") == 0) {
        test_alloc_failure();
    } else if (argc > 1 && strcmp(argv[1], "inflatefail") == 0) {
        test_fixed_inflate_failure(argc > 2 ? atoll(argv[2]) : 3);
    } else if (argc > 1 && strcmp(argv[1], "fixedfail") == 0) {
        test_fixed_alloc_failure();
    } else if (argc > 1 && strcmp(argv[1], "recordfail") == 0) {
        test_constructor_storage_failure();
    } else {
        test_value_and_copy();
        test_frame_cell_owner_drop();
        test_drop_hook();
        test_borrow_field_drop();
        test_unwind();
        test_fixed_raw_and_inflate();
        test_fixed_empty_raw();
        test_fixed_set();
        test_fixed_partial_release();
        test_block_bounds();
        test_iter_unsigned_range_wrap();
        test_fixed_generate_panic_release();
#if !defined(KIGUMI_FREESTANDING) && defined(KIGUMI_CAP_TASK_BLOCKING_POOL)
        test_blocking_pool_capacity64();
#endif
    }
    if (failures) {
        fprintf(stderr, "%d failure(s)\n", failures);
        return 1;
    }
    printf("ok\n");
    return 0;
}
