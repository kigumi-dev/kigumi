// std/time reads the clock through the target's own <time.h>: the clock ids,
// the time64 symbol redirection (musl's __clock_gettime64/__nanosleep_time64,
// NetBSD's __clock_gettime50/__nanosleep50) and wasi-libc's pointer clockid_t
// are the C library's business, not something Kigumi can guess from a target
// name.
#include <errno.h>
#include <stddef.h>
#include <stdint.h>
#include <time.h>

// The record std/platform/clock.kg models. FreeBSD, NetBSD and OpenBSD on x86
// still have a 32-bit time_t and an 8-byte timespec; refuse the call instead
// of writing past the 16-byte record.
static int rt_time_layout_ok(void) {
    return sizeof(struct timespec) == 16 && offsetof(struct timespec, tv_nsec) == 8;
}

// 0 selects CLOCK_REALTIME and any other value CLOCK_MONOTONIC. Returns 0, or
// the errno that stopped the call.
int rt_time_clock(int which, struct timespec* out) {
    if (!rt_time_layout_ok()) return EINVAL;
    clockid_t id = which == 0 ? CLOCK_REALTIME : CLOCK_MONOTONIC;
    if (clock_gettime(id, out) != 0) return errno;
    return 0;
}

// rt_once_begin's wait.
int64_t rt_sys_yield(void) {
    struct timespec req = {0, 20000};
    nanosleep(&req, NULL);
    return 20000;
}

int64_t rt_sys_now_ns(void) {
    struct timespec ts;
    if (clock_gettime(CLOCK_MONOTONIC, &ts) != 0) return -1;
    return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}

void rt_sys_sleep_ns(int64_t ns) {
    struct timespec req = {(time_t)(ns / 1000000000), (long)(ns % 1000000000)};
    while (nanosleep(&req, &req) != 0 && errno == EINTR) {
    }
}

// Returns 0, or the errno that stopped the call.
int rt_time_sleep(const struct timespec* req, struct timespec* rem) {
    if (!rt_time_layout_ok()) return EINVAL;
    if (nanosleep(req, rem) != 0) return errno;
    return 0;
}

#if defined(__unix__) || defined(__APPLE__) || defined(__ANDROID__)
#include <pthread.h>
int64_t rt_sys_thread_id(void) { return (int64_t)(uintptr_t)pthread_self(); }
#endif
