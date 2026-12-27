package vm

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf8"

	"kigumi/internal/compiler/sem"
)

// defaultReadLimit mirrors std/fs.defaultReadLimit.
const defaultReadLimit = 268435456

// clockTicksPerSecond is USER_HZ, which is 100 on every Linux architecture; Go has no sysconf.
const clockTicksPerSecond = 100

func (m *Machine) readLimited(path string, limit int64) ([]byte, error) {
	return m.readBytesFile(path, limit, false)
}

func (m *Machine) readBytesFile(path string, limit int64, prefix bool) ([]byte, error) {
	f, err := os.Open(m.resolvePath(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.IsDir() {
		return nil, syscall.EISDIR
	}
	var src io.Reader = f
	if limit >= 0 && limit < 1<<62 {
		src = io.LimitReader(f, limit+1)
	}
	b, err := io.ReadAll(src)
	switch {
	case err != nil:
		return nil, err
	case prefix && limit >= 0 && int64(len(b)) > limit:
		return b[:limit], nil
	case limit >= 0 && int64(len(b)) > limit:
		return nil, &codedError{code: 27, text: fmt.Sprintf("file is larger than the read limit of %d bytes", uint64(limit))}
	}
	return b, nil
}

func (m *Machine) registerFileReads() {
	h := m.host
	h["os.pageSize"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return mkInt(int64(os.Getpagesize()), m.numKind(sem.TyUsize))
	}
	h["os.clockTicksPerSecond"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return mkInt(clockTicksPerSecond, m.numKind(sem.TyU64))
	}
	h["fs.ReadFiles.readBytesUpTo"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		b, err := m.readLimited(pathText(a[1]), m.deref(a[2]).i)
		if err != nil {
			return m.cError(err)
		}
		return m.ok(mkBytes(b))
	}
	h["fs.ReadFiles.readPrefix"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		b, err := m.readBytesFile(pathText(a[1]), m.deref(a[2]).i, true)
		if err != nil {
			return m.cError(err)
		}
		return m.ok(mkBytes(b))
	}
	h["fs.ReadFiles.readBytes"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		b, err := m.readLimited(pathText(a[1]), defaultReadLimit)
		if err != nil {
			return m.cError(err)
		}
		return m.ok(mkBytes(b))
	}
	h["fs.ReadFiles.read"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		b, err := m.readLimited(pathText(a[1]), defaultReadLimit)
		switch {
		case err != nil:
			return m.cError(err)
		case !utf8.Valid(b):
			return m.errMsg("invalid UTF-8")
		}
		return m.ok(mkStr(b))
	}
	h["fs.File.readAt"] = readFileAt
	h["fs.Files.createWithMode"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		fh, err := os.OpenFile(m.resolvePath(pathText(a[1])), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, unixMode(m.deref(a[2]).i))
		if err != nil {
			return m.cError(err)
		}
		return m.fileRecord(fn, writableFile(fh))
	}
	h["fs.Files.remove"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		path := m.resolvePath(pathText(a[1]))
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			return m.cError(syscall.EISDIR)
		}
		if err := os.Remove(path); err != nil {
			return m.cError(err)
		}
		return m.ok(unitObj)
	}
	h["fs.File.seekStart"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return seekFile(m, a, io.SeekStart)
	}
	h["fs.File.seekCurrent"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return seekFile(m, a, io.SeekCurrent)
	}
	h["fs.File.seekEnd"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		return seekFile(m, a, io.SeekEnd)
	}
	h["fs.Files.chmod"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		raw := pathRaw(a[1])
		if !utf8.Valid(raw) {
			return m.cErrorMsg("chmod needs a path that is valid UTF-8")
		}
		if err := os.Chmod(m.resolvePath(string(raw)), unixMode(m.deref(a[2]).i)); err != nil {
			return m.cError(err)
		}
		return m.ok(unitObj)
	}
	h["fs.ReadFiles.statfs"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		total, free, avail, block, err := statfsOf(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cError(err)
		}
		u64 := m.numKind(sem.TyU64)
		stats := m.r.Types.Node(m.resultPayload(fn)).Ent
		return m.ok(mkRecord(stats, []*obj{mkInt(int64(total), u64), mkInt(int64(free), u64), mkInt(int64(avail), u64), mkInt(int64(block), u64)}))
	}
	h["fs.ReadFiles.isDir"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		info, err := os.Stat(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cError(err)
		}
		return m.ok(mkBool(info.IsDir()))
	}
	h["fs.ReadFiles.isFile"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		info, err := os.Stat(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cError(err)
		}
		return m.ok(mkBool(info.Mode().IsRegular()))
	}
	h["fs.ReadFiles.stat"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		info, err := os.Stat(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cError(err)
		}
		return m.ok(m.statFromInfo(fn, info))
	}
	h["fs.ReadFiles.lstat"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		path := m.resolvePath(pathText(a[1]))
		info, err := os.Lstat(path)
		if err != nil {
			return m.cError(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return m.cError(err)
			}
			return m.ok(m.statObj(fn, "Symlink", int64(len(target)), 0, 0))
		}
		return m.ok(m.statFromInfo(fn, info))
	}
	h["fs.ReadFiles.readLink"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		target, err := os.Readlink(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cError(err)
		}
		return m.ok(m.pathValue([]byte(target)))
	}
	h["fs.ReadFiles.realpath"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		resolved, err := m.realPath(pathRaw(a[1]))
		if err != nil {
			return m.cError(err)
		}
		return m.ok(m.pathValue([]byte(resolved)))
	}
	h["fs.ReadFiles.sameFile"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		left, err := m.realPath(pathRaw(a[1]))
		if err != nil {
			return m.cError(err)
		}
		right, err := m.realPath(pathRaw(a[2]))
		if err != nil {
			return m.cError(err)
		}
		return m.ok(mkBool(left == right))
	}
	h["fs.Files.rename"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		if err := os.Rename(m.resolvePath(pathText(a[1])), m.resolvePath(pathText(a[2]))); err != nil {
			return m.cError(err)
		}
		return m.ok(unitObj)
	}
	h["fs.ReadFiles.size"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		f, err := os.Open(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cError(err)
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return m.cError(err)
		}
		if info.IsDir() {
			// Native's size is fopen + fseek(SEEK_END), which reports EINVAL
			// for a directory; match it instead of EISDIR.
			return m.cError(syscall.EINVAL)
		}
		return m.ok(mkInt(info.Size(), m.numKind(sem.TyI64)))
	}
	h["fs.Files.removeDir"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		if err := syscall.Rmdir(m.resolvePath(pathText(a[1]))); err != nil {
			return m.cError(err)
		}
		return m.ok(unitObj)
	}
}

func (m *Machine) realPath(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", syscall.ENOENT
	}
	return filepath.EvalSymlinks(m.resolvePath(string(raw)))
}

func seekFile(m *Machine, a []*obj, whence int) *obj {
	fh := fileOf(a[0])
	if fh == nil {
		return m.cErrorMsg("file is closed")
	}
	// fseek flushes the stream's output buffer first, so its error is reported here.
	if err := fh.flush(); err != nil {
		return m.cError(err)
	}
	at, err := fh.f.Seek(m.deref(a[1]).i, whence)
	if err != nil {
		return m.cError(err)
	}
	return m.ok(mkInt(at, m.numKind(sem.TyI64)))
}

func unixMode(bits int64) os.FileMode {
	mode := os.FileMode(bits & 0o777)
	for bit, flag := range map[int64]os.FileMode{0o4000: os.ModeSetuid, 0o2000: os.ModeSetgid, 0o1000: os.ModeSticky} {
		if bits&bit != 0 {
			mode |= flag
		}
	}
	return mode
}

func readFileAt(m *Machine, fn sem.EntityID, a []*obj) *obj {
	fh := fileOf(a[0])
	if fh == nil {
		return m.cErrorMsg("file is closed")
	}
	dst := m.deref(a[2]).str()
	if len(dst) == 0 {
		return m.ok(mkInt(0, m.numKind(sem.TyUsize)))
	}
	off := m.deref(a[1]).i
	if off < 0 {
		return m.cError(syscall.EINVAL)
	}
	got, err := fh.f.ReadAt(dst, off)
	if err != nil && err != io.EOF {
		return m.cError(err)
	}
	return m.ok(mkInt(int64(got), m.numKind(sem.TyUsize)))
}

// aliasReadFiles serves Files' read methods with the ReadFiles entries directly, so a call through Files costs no extra frame.
func (m *Machine) aliasReadFiles() {
	for _, name := range []string{"open", "exists", "list", "readBytesUpTo", "readPrefix", "statfs", "readBytes", "read", "isDir", "isFile", "stat", "lstat", "readLink", "realpath", "sameFile", "size"} {
		m.host["fs.Files."+name] = m.host["fs.ReadFiles."+name]
	}
}

func (m *Machine) statFromInfo(fn sem.EntityID, info os.FileInfo) *obj {
	kind, size := "Other", int64(0)
	switch {
	case info.IsDir():
		kind = "Directory"
	case info.Mode().IsRegular():
		kind, size = "Regular", info.Size()
	}
	mode := int64(info.Mode().Perm())
	// The hosted runtime truncates st_mtime to seconds and multiplies it;
	// report the same value so a program sees one precision on both engines.
	mtime := info.ModTime().Unix() * 1000
	return m.statObj(fn, kind, size, mode, mtime)
}

func (m *Machine) statObj(fn sem.EntityID, kind string, size, mode, mtime int64) *obj {
	stat := m.r.Types.Node(m.resultPayload(fn)).Ent
	k := mkVariant(m.variantOf(m.lookup("std/fs", "Kind"), kind), nil)
	when := mkRecord(m.lookup("std/time", "SystemTime"), []*obj{mkInt(mtime, 64)})
	return mkRecord(stat, []*obj{k, mkInt(size, m.numKind(sem.TyI64)), mkInt(mode, 32), when})
}

func (m *Machine) pathValue(raw []byte) *obj {
	return mkRecord(m.lookup("std/path", "Path"), []*obj{
		mkStr([]byte(utf8Lossy(string(raw)))),
		mkBytes(append([]byte(nil), raw...)),
	})
}
