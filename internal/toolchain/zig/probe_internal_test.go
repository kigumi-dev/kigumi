package zig

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckZigBlockingBinaryFailsTheProbe(t *testing.T) {
	old := probeTimeout
	probeTimeout = 200 * time.Millisecond
	t.Cleanup(func() { probeTimeout = old })
	bin := filepath.Join(t.TempDir(), "zig")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	c := CheckZig(bin, "0.17.0")
	if c.Err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("a blocking binary must fail the probe quickly: %+v after %v", c, time.Since(start))
	}
}
