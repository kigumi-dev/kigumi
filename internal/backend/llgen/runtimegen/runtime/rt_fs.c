#include "rt.h"
#if !defined(KIGUMI_BARE)
#include <errno.h>
#include <stdio.h>
#ifdef _WIN32
#include <io.h>
#include <windows.h>
#include <sys/stat.h>
typedef struct _stat64 rt_native_stat;
#define rt_stat _stat64
#else
#include <sys/stat.h>
#include <sys/statvfs.h>
#include <unistd.h>
typedef struct stat rt_native_stat;
#define rt_stat stat
#endif

typedef struct {
    int32_t kind;
    int64_t size;
    uint32_t mode;
    int64_t mtime_ms;
} rt_fs_meta;

int32_t rt_fs_stat(const char* path, rt_fs_meta* out) {
    rt_native_stat st;
    if (rt_stat(path, &st) != 0) return -errno;
#ifdef _WIN32
    out->kind = (st.st_mode & _S_IFMT) == _S_IFREG ? 0 : (st.st_mode & _S_IFMT) == _S_IFDIR ? 1 : 2;
#else
    out->kind = S_ISREG(st.st_mode) ? 0 : S_ISDIR(st.st_mode) ? 1 : 2;
#endif
    out->size = out->kind == 0 ? (int64_t)st.st_size : 0;
    out->mode = (uint32_t)(st.st_mode & 0777);
    out->mtime_ms = (int64_t)st.st_mtime * 1000;
    return 0;
}

typedef struct {
    uint64_t total;
    uint64_t free_bytes;
    uint64_t available;
    uint64_t block_size;
} rt_fs_stats;

int32_t rt_fs_statfs(const char* path, rt_fs_stats* out) {
#ifdef _WIN32
    return -ENOSYS;
#else
    struct statvfs sv;
    if (statvfs(path, &sv) != 0) return -errno;
    uint64_t unit = sv.f_frsize ? (uint64_t)sv.f_frsize : (uint64_t)sv.f_bsize;
    out->total = (uint64_t)sv.f_blocks * unit;
    out->free_bytes = (uint64_t)sv.f_bfree * unit;
    out->available = (uint64_t)sv.f_bavail * unit;
    out->block_size = unit;
    return 0;
#endif
}

uint64_t rt_os_page_size(void) {
#ifdef _WIN32
    SYSTEM_INFO si;
    GetSystemInfo(&si);
    return (uint64_t)si.dwPageSize;
#else
    long v = sysconf(_SC_PAGESIZE);
    return v > 0 ? (uint64_t)v : 4096;
#endif
}

uint64_t rt_os_clock_ticks(void) {
#ifdef _WIN32
    return 100;
#else
    long v = sysconf(_SC_CLK_TCK);
    return v > 0 ? (uint64_t)v : 100;
#endif
}

int64_t rt_fs_pread(FILE* f, void* buf, size_t n, int64_t off) {
#ifdef _WIN32
    int fd = _fileno(f);
    int64_t saved = _telli64(fd);
    if (saved < 0) return -errno;
    HANDLE h = (HANDLE)_get_osfhandle(fd);
    if (h == INVALID_HANDLE_VALUE) return -EBADF;
    OVERLAPPED ov = {0};
    ov.Offset = (DWORD)(off & 0xffffffff);
    ov.OffsetHigh = (DWORD)((uint64_t)off >> 32);
    DWORD got = 0;
    BOOL ok = ReadFile(h, buf, (DWORD)(n > 0x7fffffff ? 0x7fffffff : n), &got, &ov);
    DWORD err = ok ? 0 : GetLastError();
    _lseeki64(fd, saved, SEEK_SET);
    if (ok) return (int64_t)got;
    switch (err) {
    case ERROR_HANDLE_EOF:
    case ERROR_BROKEN_PIPE: return 0;
    case ERROR_INVALID_HANDLE:
    case ERROR_ACCESS_DENIED: return -EBADF;
    case ERROR_NOT_ENOUGH_MEMORY:
    case ERROR_OUTOFMEMORY: return -ENOMEM;
    case ERROR_SEEK: return -ESPIPE;
    default: return -EIO;
    }
#else
    int fd = fileno(f);
    if (fd < 0) return -errno;
    for (;;) {
        ssize_t got = pread(fd, buf, n, (off_t)off);
        if (got >= 0) return (int64_t)got;
        if (errno != EINTR) return -errno;
    }
#endif
}
#endif
