//go:build !unix

package borrow

import "time"

func processCPUTime() time.Duration { return 0 }
