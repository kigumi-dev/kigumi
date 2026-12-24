package driver_test

import "testing"

func TestHeavySlotCount(t *testing.T) {
	for _, c := range []struct {
		avail    uint64
		override string
		procs    int
		want     int
	}{
		{6 << 30, "", 4, 4},
		{2 << 30, "", 4, 2},
		{100 << 20, "", 4, 1},
		{64 << 30, "", 4, 4},
		{2 << 30, "7", 4, 7},
		{2 << 30, "x", 4, 2},
	} {
		if got := heavySlotCount(c.avail, c.override, c.procs); got != c.want {
			t.Errorf("heavySlotCount(%d, %q, %d) = %d, want %d", c.avail, c.override, c.procs, got, c.want)
		}
	}
}
