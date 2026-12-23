//go:build linux

package diag_test

import (
	"bytes"
	"testing"

	"kigumi/internal/devkit/pty"
	"kigumi/internal/lang/diag"
)

func TestPrettyForFollowsWriterMode(t *testing.T) {
	defer diag.UsePretty(false)
	if err := diag.UsePrettyMode("auto"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if diag.PrettyFor(&buf) {
		t.Fatal("a buffer is not a terminal")
	}
	master, slave, err := pty.Open()
	if err != nil {
		t.Skipf("pty unavailable: %v", err)
	}
	defer master.Close()
	defer slave.Close()
	if !diag.PrettyFor(slave) {
		t.Fatal("a pty is a terminal")
	}
	if err := diag.UsePrettyMode("always"); err != nil {
		t.Fatal(err)
	}
	if !diag.PrettyFor(&buf) {
		t.Fatal("always must force pretty output")
	}
	if err := diag.UsePrettyMode("never"); err != nil {
		t.Fatal(err)
	}
	if diag.PrettyFor(slave) {
		t.Fatal("never must disable pretty output")
	}
	if err := diag.UsePrettyMode("banana"); err == nil {
		t.Fatal("invalid pretty mode was accepted")
	}
}
