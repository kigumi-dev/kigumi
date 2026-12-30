package zig

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// probeTimeout bounds `zig version`; a binary that blocks fails the probe instead of hanging the build.
var probeTimeout = 10 * time.Second

var (
	versionMu    sync.Mutex
	versionCache = map[string]string{}
)

// Version runs `zig version`, cached by Fingerprint so a repeated call
// with an unchanged binary never invokes zig again.
func Version(path string) (string, error) {
	fp, err := Fingerprint(path)
	if err != nil {
		return "", err
	}
	versionMu.Lock()
	if v, ok := versionCache[fp]; ok {
		versionMu.Unlock()
		return v, nil
	}
	versionMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(out))
	versionMu.Lock()
	versionCache[fp] = v
	versionMu.Unlock()
	return v, nil
}
