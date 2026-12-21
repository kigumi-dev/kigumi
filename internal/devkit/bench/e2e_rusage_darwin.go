//go:build darwin

package bench

import (
	"os/exec"
	"syscall"
)

// maxRSSKiB converts Darwin's byte-valued ru_maxrss to KiB.
func maxRSSKiB(cmd *exec.Cmd) int64 {
	if cmd.ProcessState == nil {
		return 0
	}
	ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	if !ok {
		return 0
	}
	return int64(ru.Maxrss) / 1024
}
