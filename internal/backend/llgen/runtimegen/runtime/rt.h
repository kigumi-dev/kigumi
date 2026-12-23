// Shared by rt_core.c and the rt_sys_*.c layer: the boxed value model and
// the core helpers a system layer builds on.
#ifndef KIGUMI_RT_H
#define KIGUMI_RT_H
#include <stddef.h>
#include <stdint.h>
#ifdef KIGUMI_CAP_TASK_THREADS
#define KIGUMI_THREADS
#endif
#ifdef KIGUMI_THREADS
#include <stdatomic.h>
// Under the thread profile a value's last reference can be dropped on a
// worker other than the one that made it, so rc is atomic.
#define KG_RC _Atomic int
#else
#define KG_RC int
#endif
typedef struct rt_type rt_type;
typedef struct rt_vdesc rt_vdesc;
typedef struct rt_tnode rt_tnode;
typedef struct rt_felem rt_felem;
enum { K_INT = 1,
       K_FLOAT,
       K_BOOL,
       K_STR,
       K_BYTES,
       K_CHAR,
       K_UNIT,
       K_RECORD,
       K_VARIANT,
       K_ARRAY,
       K_CLOSURE,
       K_BOX,
       K_CELL,
       K_OPAQUE,
       K_PTR,
       K_FIXED };

typedef struct obj* val;
typedef val (*adapter_fn)(val env, val args);
typedef val (*std_op_fn)(int n, val* a);
struct obj {
    int kind;
    int nk;
    KG_RC rc;
    int owned;
    struct rt_allocator* al;
    union rt_value {
        int64_t i;
#ifdef KIGUMI_INT128
        // 128-bit integers: lo aliases i.
        struct {
            int64_t lo, hi;
        } w;
#endif
        double f;
        int b;
        uint32_t c;
        struct {
            const char* data;
            int64_t len;
        } s;
        struct {
            rt_type* type;
            int64_t n;
            val* fields;
        } rec;
        struct {
            rt_vdesc* v;
            int64_t n;
            val* payload;
        } var;
        struct {
            val* items;
            int64_t len, cap, head;
        } arr;
        struct {
            // items is the element vals; NULL while the payload is still the raw bytes at data, described by el.
            val* items;
            int64_t len;
            const rt_felem* el;
            void* data;
        } fix;
        struct {
            adapter_fn fn;
            val env;
            const char* key;
            uint32_t lent;
            int async;
        } clo;
        struct {
            // dyn is the interned runtime type of v; its desc, or its generic type's base, describes v.
            rt_tnode* dyn;
            val v;
            // vt holds one adapter per requirement of the interface the
            // value was boxed as.
            void** vt;
            // src is the `&mut` cell an `&mut Interface` view lends self through, else NULL.
            val src;
        } box;
        struct {
            val v;
        } cell;
        struct {
            const char* kind;
            void* data;
        } op;
        void* p;
    } u;
};
// How a raw FixedArray payload reads and writes one element slot; box returns an owned val, store consumes one.
struct rt_felem {
    int32_t size;
    val (*box)(const void* slot);
    void (*store)(void* slot, val v);
};
struct rt_type {
    const char* name;
    int kind;
    int nfields;
    const char** fields;
    int nvariants;
    rt_vdesc** variants;
    void* drop;
    // borrow_fields bits the fields holding a borrow (`&'a T`);
    // rt_release/rt_copy skip them, since the record never owns them.
    uint64_t borrow_fields;
    // private_fields bits the fields a type keeps private; debug and the
    // derived Display print <private> instead of their value, as the
    // compiler-side display does.
    uint64_t private_fields;
    // base is the entity's descriptor when this one names a single instantiation of a generic type, and tnode
    // the interned runtime type it describes (NULL for a descriptor no single type owns).
    rt_type* base;
    rt_tnode* tnode;
};
// A runtime type is an interned node, so identity is pointer equality; a const's (nargs -1) 128-bit words and value
// sit in args[0..2]. A type value is the node itself, whose leading fields read as an immortal Int.
struct rt_tnode {
    int kind, nk;
    KG_RC rc;
    int owned;
    struct rt_allocator* al;
    uint64_t ctor;
    // desc describes values of this type: its own descriptor (desc->tnode is this node), or for an instantiation of
    // a generic type, until a record of it needs its own, the generic type's.
    rt_type* desc;
    int32_t nargs;
    uint32_t hash;
    rt_tnode* args[];
};
// desc is written under the table's lock but read without it, so a reader sees the descriptor's fields filled.
#define TN_DESC(x) __atomic_load_n(&(x)->desc, __ATOMIC_ACQUIRE)
#define TN_SET_DESC(x, d) __atomic_store_n(&(x)->desc, (d), __ATOMIC_RELEASE)
// nullary is this variant's payload-free value: immortal, filled once by
// rt_init_nullary, so constructing it allocates nothing.
struct rt_vdesc {
    const char* name;
    rt_type* adt;
    int index;
    int npayload;
    struct obj nullary;
};
// The emitted %rt_variant global reserves RT_OBJ_SLOT bytes for nullary at
// this offset; llgen (emit_data.go) must agree with both.
#define RT_OBJ_SLOT 64
_Static_assert(offsetof(struct obj, u.fix.items) == offsetof(struct obj, u.arr.items) && offsetof(struct obj, u.fix.len) == offsetof(struct obj, u.arr.len), "a FixedArray shares the array fields");
_Static_assert(sizeof(struct obj) <= RT_OBJ_SLOT, "struct obj outgrew the emitted variant slot");
_Static_assert(offsetof(rt_vdesc, nullary) == 2 * sizeof(void*) + 2 * sizeof(int), "rt_vdesc prefix does not match the emitted %rt_variant");

typedef struct {
    char* p;
    size_t len, cap;
} buf;

#ifndef KG_DEFAULT
#define KG_DEFAULT __attribute__((visibility("default")))
#endif
// ---- system layer (rt_sys_weak.c; hosted std overrides the weak symbols) ----
KG_DEFAULT void rt_sys_write(int fd, const char* p, size_t n);
KG_DEFAULT void rt_sys_exit(int code);
// Ends the process abnormally (SIGABRT where there is one) without running atexit handlers.
KG_DEFAULT void rt_sys_abort(void);
// Waits a little for another thread and returns the nanoseconds it waited, 0 for a plain spin.
KG_DEFAULT int64_t rt_sys_yield(void);
// The monotonic clock in nanoseconds, the clock of std/time's Instant; -1 when the platform has none.
KG_DEFAULT int64_t rt_sys_now_ns(void);
// Sleeps the calling thread for ns nanoseconds.
KG_DEFAULT void rt_sys_sleep_ns(int64_t ns);
// An id of the calling thread, or 0 when the platform has none.
KG_DEFAULT int64_t rt_sys_thread_id(void);
KG_DEFAULT int rt_sys_close(int fd);
// A random word for keyed hashing, or 0 when the platform has none.
KG_DEFAULT int64_t rt_sys_seed(void);
// Called once per OS thread that runs Kigumi code; a hosted POSIX target installs its stack-overflow guard here.
KG_DEFAULT void rt_sys_stack_guard(void);
KG_DEFAULT void rt_sys_stack_force(void);
// Runs in the fatal signal handler and must be async-signal-safe.
KG_DEFAULT void rt_sys_fault_cleanup(void);

// ---- export(C) termination frame and once-only init (rt_foreign.inc) ----
#define KG_HIDDEN __attribute__((visibility("hidden")))
KG_HIDDEN int rt_foreign_enter(void);
KG_HIDDEN void rt_foreign_leave(int base);
typedef struct {
    int state;
    uintptr_t owner;
} kg_once;
KG_HIDDEN int rt_once_begin(kg_once* once);
KG_HIDDEN void rt_once_end(kg_once* once);

// ---- core helpers ----
void rt_panic(const char* msg);
void rt_panicf(const char* fmt, const char* a);
val rt_retain(val v);
void rt_release(val v);
val rt_deref(val v);
val rt_unit(void);
val rt_int(int64_t i, int nk);
val rt_float(double f, int nk);
val rt_bool(int b);
val rt_str(const char* data, int64_t len);
val rt_str_take(char* data, int64_t len);
val strdup_val(const char* s, int64_t len);
val bytes_val(const char* s, int64_t len);
val rt_from_cstr(const char* s);
val rt_ptr(void* p);
val rt_array(int64_t n, val* items);
val rt_fixed(int64_t n, val* items);
val rt_fixed_raw(const rt_felem* el, int64_t n);
void* rt_fixed_data(val v);
val rt_fixed_vals(int64_t n);
void rt_fixed_put(val a, val x);
void rt_fixed_set(val a, int64_t i, val x);
void rt_push(val a, val x);
val rt_record(rt_type* t, int64_t n, val* fields);
val rt_nullary(rt_vdesc* d);
void rt_const_variant(void* slot, val* payload, rt_vdesc* d, int64_t n);
void rt_const_record(void* slot, val* fields, rt_type* t, int64_t n);
void rt_const_num(void* slot, int kind, int nk, int64_t i, double f);
void rt_const_text(void* slot, int kind, const char* data, int64_t len);
void rt_init_nullary(int ntypes, rt_type** types);
void rt_fnitem_init(void* slot, adapter_fn fn, int async);
void rt_stditem_init(void* slot, const char* key, uint32_t lent);
void rt_fnitem_lent(void* slot, int lent);
val rt_closure_lent(val v, int lent);
val rt_callv(val f, int n, val* args);
val rt_callv_m(val f, int n, val* args, uint32_t lent, uint32_t given);
val rt_callv_lent(val f, int n, val* args);
int64_t rt_callv_i64_m(val f, int n, val* args, uint32_t lent, uint32_t given);
void rt_cell_init(void* slot, val x, int lent);
val rt_cell_take(val c);
val rt_ref_view(val a);
val rt_copy(val v);
val rt_copy_mut(val v);
void rt_setindex_copy(val base, val idx, val src, const char* site);
void rt_setfield_copy(val r, int64_t i, val src);
void rt_secure_zero(volatile unsigned char* p, int64_t n);
val rt_opaque(const char* kind, void* data);
val rt_some(val v);
val rt_none(void);
val rt_ok(val v);
val rt_err_val(val e);
val rt_err_msg(const char* msg);
val rt_make_record(const char* tname, int n, val* fields);
val rt_display(val v);
void display_into(buf* b, val v, int canon);
const char* rt_cstr(val s);
void rt_bput(buf* b, const char* s, size_t n);
void rt_bputs(buf* b, const char* s);
int rt_utf8_valid(const char* s, int64_t n);
rt_type* rt_find_type(const char* name);
int rt_equal(val a, val b);

// ---- Zig rt_float: shortest round-trip formatting, correctly rounded parsing ----
void rt_format_float(double x, int f32, char* out, size_t n);
int rt_parse_f64(const char* s, const char** end, double* out, int* erange);
int rt_parse_f32(const char* s, const char** end, float* out, int* erange);
#endif
