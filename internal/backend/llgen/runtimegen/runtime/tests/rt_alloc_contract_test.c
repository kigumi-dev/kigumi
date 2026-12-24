// Runs every `alloc none` and `explicit` std op on large operands under allocation counters and wrapped libc allocators.
// It cannot see allocations made inside libc itself. Driven by TestStdOpsHonourTheirAllocFact.
#include "rt_core.c"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>

static int64_t g_wrapped;
void* __real_malloc(size_t);
void* __real_calloc(size_t, size_t);
void* __real_realloc(void*, size_t);
void* __real_aligned_alloc(size_t, size_t);
int __real_posix_memalign(void**, size_t, size_t);
char* __real_strdup(const char*);
char* __real_strndup(const char*, size_t);
void* __real_mmap(void*, size_t, int, int, int, off_t);
void* __wrap_malloc(size_t n) {
    g_wrapped++;
    return __real_malloc(n);
}
void* __wrap_calloc(size_t n, size_t m) {
    g_wrapped++;
    return __real_calloc(n, m);
}
void* __wrap_realloc(void* p, size_t n) {
    g_wrapped++;
    return __real_realloc(p, n);
}
void* __wrap_aligned_alloc(size_t a, size_t n) {
    g_wrapped++;
    return __real_aligned_alloc(a, n);
}
int __wrap_posix_memalign(void** p, size_t a, size_t n) {
    g_wrapped++;
    return __real_posix_memalign(p, a, n);
}
char* __wrap_strdup(const char* s) {
    g_wrapped++;
    return __real_strdup(s);
}
char* __wrap_strndup(const char* s, size_t n) {
    g_wrapped++;
    return __real_strndup(s, n);
}
void* __wrap_mmap(void* a, size_t n, int p, int f, int fd, off_t o) {
    g_wrapped++;
    return __real_mmap(a, n, p, f, fd, o);
}

static val unit_adapter(val env, val args) {
    (void)env;
    (void)args;
    return rt_unit();
}

static int failures;

// run calls op once and reports the three counters: the ambient allocator, a handed one, and every libc allocation.
static void run(const char* name, int op, int n, val* args, int explicit_op) {
    for (int i = 0; i < n; i++) rt_retain(args[i]);  // ops consume their arguments; the checked runtime poisons a freed one
    int64_t d0 = g_alloc_default, e0 = g_alloc_explicit, l0 = g_alloc_libc, w0 = g_wrapped;
    val r = rt_std_id(op, n, args);
    int64_t d = g_alloc_default - d0, e = g_alloc_explicit - e0, l = g_alloc_libc - l0, w = g_wrapped - w0;
    (void)r;
    int bad = explicit_op ? (d != 0 || w != 0 || e == 0) : (d != 0 || e != 0 || l != 0 || w != 0);
    printf("PROBE %s default=%lld explicit=%lld entry=%lld libc=%lld%s\n", name, (long long)d, (long long)e, (long long)l, (long long)w, bad ? " BAD" : "");
    if (bad) failures++;
}

#define PROBE(op, n, ...)                      \
    do {                                       \
        val args_[] = {__VA_ARGS__, NULL};     \
        run(#op, OP_##op, n, args_, 0);        \
    } while (0)

int main(void) {
    // Ordering is a program type the runtime finds by name; payload-free variants are immortal descriptors.
    static rt_vdesc ord_less, ord_equal, ord_greater;
    V_Less = &ord_less;
    V_Equal = &ord_equal;
    V_Greater = &ord_greater;
    static char big_a[8192], big_b[8192];
    memset(big_a, 'a', sizeof big_a);
    memset(big_b, 'a', sizeof big_b);
    big_b[sizeof big_b - 1] = 'b';
    val i1 = rt_int(1, 64), i2 = rt_int(2, 64), i0 = rt_int(0, 64);
    val ibig = rt_int((int64_t)1 << 40, 64), ibig2 = rt_int(((int64_t)1 << 40) + 1, 64), imid = rt_int(70000, 32);
    val f1 = rt_float(1.5, 64 | 512), f2 = rt_float(2.5, 64 | 512);
    val s_long_a = rt_str(big_a, 4096), s_long_b = rt_str(big_b, 4096);
    val bytes_a = bytes_val(big_a, 4096), bytes_b = bytes_val(big_b, 4096), bytes_short = bytes_val("abcd", 4);
    val buf = bytes_val(big_a, 8192), src = rt_str(big_b, 4096);
    val arr_big = rt_array(1, (val[]){ibig});
    val arr = rt_array(2, (val[]){ibig, s_long_a});
    val fixed = rt_fixed(2, (val[]){ibig, s_long_b});
    val box = rt_opaque("Box", rt_cell(ibig));
    val fn = rt_closure(unit_adapter, 0, NULL);
    val uninit = rt_opaque("Uninit", rt_cell(NULL));
    val block = block_try_new(8192);

    PROBE(EQUALS, 2, i1, i2);
    PROBE(EQUALS, 2, ibig, ibig2);
    PROBE(EQUALS, 2, imid, imid);
    PROBE(EQUALS, 2, f1, f2);
    PROBE(EQUALS, 2, s_long_a, s_long_b);
    PROBE(EQUALS, 2, bytes_a, bytes_b);
    PROBE(EQUALS, 2, arr, arr);
    PROBE(EQUALS, 2, arr, arr_big);
    PROBE(COMPARE_TO, 2, ibig, ibig2);
    PROBE(COMPARE_TO, 2, imid, i0);
    PROBE(COMPARE_TO, 2, f1, f2);
    PROBE(COMPARE_TO, 2, s_long_a, s_long_b);
    PROBE(COMPARE_TO, 2, bytes_a, bytes_b);
    PROBE(COMPARE_TO, 2, bytes_a, bytes_short);
#ifdef KIGUMI_INT128
    {
        val w1 = rt_box_int128(-1, 0x7fffffff, 128), w2 = rt_box_int128(1, 0x7fffffff, 128);
        PROBE(EQUALS, 2, w1, w2);
        PROBE(EQUALS, 2, w1, w1);
        PROBE(COMPARE_TO, 2, w1, w2);
    }
#endif
    PROBE(SUBTLE_CT_EQ, 2, bytes_a, bytes_a);
    PROBE(SUBTLE_CT_EQ, 2, bytes_a, bytes_b);
    PROBE(SUBTLE_CT_EQ, 2, bytes_a, bytes_short);
    PROBE(SECRET_EQ_BYTES, 2, bytes_a, bytes_a);
    PROBE(SECRET_EQ_BYTES, 2, bytes_a, bytes_b);
    PROBE(SECRET_EQ_BYTES, 2, bytes_a, bytes_short);
    PROBE(SECURE_ERASE, 1, arr);
    PROBE(SECURE_ERASE, 1, bytes_b);
    PROBE(SECURE_ERASE, 1, fixed);
    PROBE(BOX_WITH, 2, box, fn);
    PROBE(BOX_WITH_MUT, 2, box, fn);
    PROBE(BOX_INTO, 1, box);
    PROBE(UNINIT_INITIALIZE, 2, uninit, ibig);
    PROBE(UNINIT_BORROW, 1, uninit);
    PROBE(UNINIT_BORROW_MUT, 1, uninit);
    PROBE(UNINIT_TAKE, 1, uninit);
    PROBE(UNINIT_INITIALIZE, 2, uninit, s_long_a);
    PROBE(UNINIT_DROP, 1, uninit);
    PROBE(BYTE_BUFFER_SET, 3, buf, rt_int(5000, 64), rt_int(255, 8));
    PROBE(BYTE_BUFFER_SET, 3, buf, i1, i2);
    PROBE(BYTE_BUFFER_COPY_FROM, 5, buf, rt_int(4096, 64), src, i0, rt_int(4096, 64));
    PROBE(BYTE_BUFFER_COPY_FROM, 5, buf, i0, src, i0, i0);
    PROBE(BYTE_BUFFER_FREEZE, 1, buf);
    PROBE(BYTE_BUFFER_FREEZE_STRING, 1, buf);
    PROBE(BLOCK_GET, 2, block, rt_int(8191, 64));
    PROBE(BLOCK_GET, 2, block, i0);
    PROBE(BLOCK_SET, 3, block, rt_int(8191, 64), rt_int(255, 8));
    PROBE(BLOCK_SET, 3, block, i1, i2);

    // ALLOCATOR_SCOPE allocates its wrapper, but only through the arena it is handed.
    arena* ar = calloc(1, sizeof *ar);
    ar->a.alloc = arena_alloc;
    ar->a.free = arena_free;
    amalloc(&ar->a, 16);
    val handle = rt_opaque("AllocatorHandle", ar);
    {
        val args_[] = {handle, NULL};
        run("ALLOCATOR_SCOPE", OP_ALLOCATOR_SCOPE, 1, args_, 1);
    }
    // Controls: the shapes a source scan misses must still move a counter.
    {
        int64_t w0 = g_wrapped;
        void* (*volatile pf)(size_t) = malloc;
        char* p = pf(8);
        *(volatile char*)p = 1;
        free(p);
        printf("CONTROL function-pointer-malloc %lld\n", (long long)(g_wrapped - w0));
        w0 = g_wrapped;
        void* (*volatile pa)(size_t, size_t) = aligned_alloc;
        char* q = pa(64, 64);
        *(volatile char*)q = 1;
        free(q);
        printf("CONTROL aligned_alloc %lld\n", (long long)(g_wrapped - w0));
        w0 = g_wrapped;
        void* m = mmap(NULL, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
        printf("CONTROL mmap %lld\n", (long long)(g_wrapped - w0));
        munmap(m, 4096);
        w0 = g_wrapped;
        char* (*volatile ps)(const char*, size_t) = strndup;
        char* d = ps("abc", 2);
        *(volatile char*)d = 1;
        free(d);
        printf("CONTROL strndup %lld\n", (long long)(g_wrapped - w0));
        int64_t d0 = g_alloc_default;
        val boxed = rt_int(1 << 20, 64);
        printf("CONTROL boxed-int %lld\n", (long long)(g_alloc_default - d0));
        (void)boxed;
    }
    return failures ? 1 : 0;
}
