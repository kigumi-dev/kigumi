//go:build !linux

package vm

import "syscall"

func statfsOf(string) (total, free, avail, block uint64, err error) {
	return 0, 0, 0, 0, syscall.ENOSYS
}
