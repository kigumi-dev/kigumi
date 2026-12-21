//go:build unix && !darwin

package bench

import (
	"os/exec"
	"syscall"
)

// maxRSSKiB reads the finished child's peak RSS; Unix rusage reports ru_maxrss in KiB outside Darwin.
func maxRSSKiB(cmd *exec.Cmd) int64 {
	if cmd.ProcessState == nil {
		return 0
	}
	ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	if !ok {
		return 0
	}
	return int64(ru.Maxrss)
}
