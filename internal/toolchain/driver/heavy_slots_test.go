package driver_test

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// Native builds hold the IR and a zig process each, so their parallelism follows free memory, not only GOMAXPROCS.
const heavyBuildBytes = 1 << 30

var heavySlots = sync.OnceValue(func() chan struct{} {
	n := heavySlotCount(memAvailable(), os.Getenv("KIGUMI_TEST_HEAVY_SLOTS"), runtime.GOMAXPROCS(0))
	return make(chan struct{}, n)
})

func heavySlotCount(avail uint64, override string, procs int) int {
	if n, err := strconv.Atoi(override); err == nil && n > 0 {
		return n
	}
	n := int(avail / heavyBuildBytes)
	return max(1, min(n, procs))
}

func memAvailable() uint64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 1 << 62
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), "MemAvailable:"); ok {
			if kb, err := strconv.ParseUint(strings.Fields(rest)[0], 10, 64); err == nil {
				return kb << 10
			}
		}
	}
	return 1 << 62
}

func withHeavySlot(f func()) {
	slots := heavySlots()
	slots <- struct{}{}
	defer func() { <-slots }()
	f()
}
