//go:build linux

package vm

import "syscall"

func statfsOf(path string) (total, free, avail, block uint64, err error) {
	var st syscall.Statfs_t
	if err = syscall.Statfs(path, &st); err != nil {
		return
	}
	unit := uint64(st.Frsize)
	if unit == 0 {
		unit = uint64(st.Bsize)
	}
	return uint64(st.Blocks) * unit, uint64(st.Bfree) * unit, uint64(st.Bavail) * unit, unit, nil
}
