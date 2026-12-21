package driver

import (
	"bytes"
	"strings"
	"testing"

	"kigumi/internal/backend/vm"
)

func TestDropDoneLineDoesNotRequireWholeMarkerInOneChunk(t *testing.T) {
	marker := []byte(testDoneLine)
	for split := 0; split <= len(marker); split++ {
		res := &vm.Result{Chunks: []vm.Chunk{
			{Stream: "stderr", Data: []byte("before")},
			{Stream: "stderr", Data: append([]byte(nil), marker[:split]...)},
			{Stream: "stdout", Data: []byte("out")},
			{Stream: "stderr", Data: append([]byte(nil), marker[split:]...)},
			{Stream: "stderr", Data: []byte("after")},
		}}
		if !dropDoneLine(res) {
			t.Fatalf("split %d: done marker not recognized", split)
		}
		if got := chunkText(res, "stderr"); got != "beforeafter" {
			t.Errorf("split %d: stderr = %q, want %q", split, got, "beforeafter")
		}
		if got := chunkText(res, "stdout"); got != "out" {
			t.Errorf("split %d: stdout = %q, want %q", split, got, "out")
		}
	}
}

func TestDropDoneLineAbsentLeavesChunks(t *testing.T) {
	res := &vm.Result{Chunks: []vm.Chunk{{Stream: "stderr", Data: []byte("error: boom\n")}}}
	if dropDoneLine(res) {
		t.Fatal("reported a done line in chunks without one")
	}
	if got := strings.Join([]string{chunkText(res, "stderr")}, ""); got != "error: boom\n" {
		t.Errorf("stderr = %q", got)
	}
}

func TestDropDoneLineKeepsTextAroundMarker(t *testing.T) {
	marker := []byte(testDoneLine)
	for split := 0; split <= len(marker); split++ {
		prefix := append([]byte("before"), marker[:split]...)
		suffix := append([]byte(nil), marker[split:]...)
		suffix = append(suffix, []byte("middleafter")...)
		res := &vm.Result{Chunks: []vm.Chunk{
			{Stream: "stderr", Data: prefix},
			{Stream: "stderr", Data: suffix},
		}}
		if !dropDoneLine(res) {
			t.Fatalf("split %d: done marker not recognized", split)
		}
		if got := bytes.Join(chunkData(res, "stderr"), nil); string(got) != "beforemiddleafter" {
			t.Errorf("split %d: stderr = %q, want %q", split, got, "beforemiddleafter")
		}
	}
}

func chunkData(res *vm.Result, stream string) [][]byte {
	var out [][]byte
	for _, c := range res.Chunks {
		if c.Stream == stream {
			out = append(out, c.Data)
		}
	}
	return out
}
