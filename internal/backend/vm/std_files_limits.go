package vm

import (
	"fmt"
	"io"
	"os"
	"syscall"
	"unicode/utf8"

	"kigumi/internal/backend/vm/host/shell"
	"kigumi/internal/compiler/sem"
)

// defaultReadLimit mirrors std/fs.defaultReadLimit.
const defaultReadLimit = 268435456

func (m *Machine) readLimited(path string, limit int64) ([]byte, string) {
	f, err := os.Open(m.resolvePath(path))
	if err != nil {
		return nil, shell.OSErrText(err)
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.IsDir() {
		return nil, shell.OSErrText(syscall.EISDIR)
	}
	var src io.Reader = f
	if limit >= 0 && limit < 1<<62 {
		src = io.LimitReader(f, limit+1)
	}
	b, err := io.ReadAll(src)
	switch {
	case err != nil:
		return nil, shell.OSErrText(err)
	case limit >= 0 && int64(len(b)) > limit:
		return nil, fmt.Sprintf("file is larger than the read limit of %d bytes", uint64(limit))
	}
	return b, ""
}

func (m *Machine) registerFileReads() {
	h := m.host
	h["fs.ReadFiles.readBytesUpTo"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		b, bad := m.readLimited(pathText(a[1]), deref(a[2]).i)
		if bad != "" {
			return m.cErrorMsg(bad)
		}
		return m.ok(mkBytes(b))
	}
	h["fs.ReadFiles.readBytes"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		b, bad := m.readLimited(pathText(a[1]), defaultReadLimit)
		if bad != "" {
			return m.cErrorMsg(bad)
		}
		return m.ok(mkBytes(b))
	}
	h["fs.ReadFiles.read"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		b, bad := m.readLimited(pathText(a[1]), defaultReadLimit)
		switch {
		case bad != "":
			return m.cErrorMsg(bad)
		case !utf8.Valid(b):
			return m.errMsg("invalid UTF-8")
		}
		return m.ok(mkStr(b))
	}
	h["fs.File.readAt"] = readFileAt
	h["fs.Files.createWithMode"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		fh, err := os.OpenFile(m.resolvePath(pathText(a[1])), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, unixMode(deref(a[2]).i))
		if err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
		}
		return m.fileRecord(fn, writableFile(fh))
	}
	h["fs.Files.remove"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		path := m.resolvePath(pathText(a[1]))
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			return m.cErrorMsg(shell.OSErrText(syscall.EISDIR))
		}
		if err := os.Remove(path); err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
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
		if err := os.Chmod(m.resolvePath(pathText(a[1])), unixMode(deref(a[2]).i)); err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
		}
		return m.ok(unitObj)
	}
	h["fs.ReadFiles.isDir"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		info, err := os.Stat(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
		}
		return m.ok(mkBool(info.IsDir()))
	}
	h["fs.ReadFiles.isFile"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		info, err := os.Stat(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
		}
		return m.ok(mkBool(info.Mode().IsRegular()))
	}
	h["fs.ReadFiles.stat"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		info, err := os.Stat(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
		}
		kind, size := "Other", int64(0)
		switch {
		case info.IsDir():
			kind = "Directory"
		case info.Mode().IsRegular():
			kind, size = "Regular", info.Size()
		}
		stat := m.r.Types.Node(m.resultPayload(fn)).Ent
		k := mkVariant(m.variantOf(m.lookup("std/fs", "Kind"), kind), nil)
		mode := int64(info.Mode().Perm())
		// The hosted runtime truncates st_mtime to seconds and multiplies it;
		// report the same value so a program sees one precision on both engines.
		mtime := info.ModTime().Unix() * 1000
		when := mkRecord(m.lookup("std/time", "SystemTime"), []*obj{mkInt(mtime, 64)})
		return m.ok(mkRecord(stat, []*obj{k, mkInt(size, m.numKind(sem.TyI64)), mkInt(mode, 32), when}))
	}
	h["fs.Files.rename"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		if err := os.Rename(m.resolvePath(pathText(a[1])), m.resolvePath(pathText(a[2]))); err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
		}
		return m.ok(unitObj)
	}
	h["fs.ReadFiles.size"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		f, err := os.Open(m.resolvePath(pathText(a[1])))
		if err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
		}
		if info.IsDir() {
			// Native's size is fopen + fseek(SEEK_END), which reports EINVAL
			// for a directory; match it instead of EISDIR.
			return m.cErrorMsg(shell.OSErrText(syscall.EINVAL))
		}
		return m.ok(mkInt(info.Size(), m.numKind(sem.TyI64)))
	}
	h["fs.Files.removeDir"] = func(m *Machine, fn sem.EntityID, a []*obj) *obj {
		if err := syscall.Rmdir(m.resolvePath(pathText(a[1]))); err != nil {
			return m.cErrorMsg(shell.OSErrText(err))
		}
		return m.ok(unitObj)
	}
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
	at, err := fh.f.Seek(deref(a[1]).i, whence)
	if err != nil {
		return m.cErrorMsg(shell.OSErrText(err))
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
	dst := deref(a[2]).str()
	if len(dst) == 0 {
		return m.ok(mkInt(0, m.numKind(sem.TyUsize)))
	}
	off := deref(a[1]).i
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
	for _, name := range []string{"open", "exists", "list", "readBytesUpTo", "readBytes", "read", "isDir", "isFile", "stat", "size"} {
		m.host["fs.Files."+name] = m.host["fs.ReadFiles."+name]
	}
}
