// Package rtcache is the content-addressed cache of the C and Zig runtime: staged sources and compiled objects,
// each published into place by one atomic rename so parallel builds and processes share it without a lock file.
package rtcache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Dir is the cache directory; entries live at <Dir>/<kind>/<key>.
type Dir string

// Open returns the runtime cache under a kigumi cache root.
func Open(cacheRoot string) Dir { return Dir(filepath.Join(cacheRoot, "kigumi", "runtime")) }

var locks sync.Map

// Key hashes parts, each length-prefixed so no two part lists collide.
func Key(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s\x00", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// Publish returns the entry <kind>/<key>, filling a missing one with build in a private stage directory.
// A process that loses the rename race keeps the winner's entry, which has the same content.
func (d Dir) Publish(kind, key string, build func(stage string) error) (string, error) {
	parent := filepath.Join(string(d), kind)
	path := filepath.Join(parent, key)
	if exists(path) {
		return path, nil
	}
	mu, _ := locks.LoadOrStore(path, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	if exists(path) {
		return path, nil
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	sweep(parent)
	stage, err := os.MkdirTemp(parent, ".stage-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err := build(stage); err != nil {
		return "", err
	}
	if err := os.Rename(stage, path); err != nil && !exists(path) {
		return "", err
	}
	return path, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// sweep removes stage directories a killed build left behind.
func sweep(parent string) {
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), ".stage-") && time.Since(info.ModTime()) > time.Hour {
			os.RemoveAll(filepath.Join(parent, e.Name()))
		}
	}
}
