package rtcache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPublishFillsOnceAndSweepsOldStages(t *testing.T) {
	d := Open(t.TempDir())
	builds := 0
	fill := func(stage string) error {
		builds++
		return os.WriteFile(filepath.Join(stage, "x"), []byte("x"), 0o644)
	}
	a, err := d.Publish("obj", "k", fill)
	if err != nil {
		t.Fatal(err)
	}
	b, err := d.Publish("obj", "k", fill)
	if err != nil || a != b || builds != 1 {
		t.Fatalf("second publish: %v %s %s builds=%d", err, a, b, builds)
	}
	old := filepath.Join(filepath.Dir(a), ".stage-old")
	if err := os.Mkdir(old, 0o700); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Publish("obj", "k2", fill); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("a stage older than an hour survived")
	}
}

func TestKeyIsUnambiguous(t *testing.T) {
	if Key("ab", "c") == Key("a", "bc") || Key("a") != Key("a") {
		t.Fatal("key collides or is unstable")
	}
}
