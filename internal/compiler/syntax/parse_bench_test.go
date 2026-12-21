//go:build unix

package syntax_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"kigumi/internal/compiler/syntax"
	"kigumi/internal/lang/token"
)

const benchUnit = `
pub type Point%d = {
    pub x Int
    pub y Int
}

pub fn Point%d.len(self) -> Int {
    let dx = self.x
    let dy = self.y
    dx * dx + dy * dy
}

fn classify%d(n: Int) -> String {
    match n {
        0 -> "zero"
        _ -> if n < 0 {
            "negative"
        } else {
            "positive"
        }
    }
}

fn sum%d(xs: Array[Int]) -> Int {
    let mut total = 0
    for x in xs {
        total = total + x
    }
    total
}

fn makeAdder%d(n: Int) -> fn(Int) -> Int {
    (m: Int) => m + n
}
`

func genSource(n int) string {
	var sb strings.Builder
	for i := 0; sb.Len() < n; i++ {
		sb.WriteString(strings.ReplaceAll(benchUnit, "%d", itoa(i)))
	}
	return sb.String()
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	neg := i < 0
	if neg {
		i = -i
	}
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}

func benchmarkParse(b *testing.B, size int) {
	src := []byte(genSource(size))
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	for b.Loop() {
		tree := syntax.Parse(token.NewFile("bench.kg", src))
		if tree.HasErrors() {
			for _, d := range tree.Diags {
				b.Errorf("%s", d.Msg)
			}
			b.FailNow()
		}
	}
}

// BenchmarkParse10KiB and BenchmarkParse1MiB parse representative source
// at two sizes, so an O(n^2) pass or a cache effect past a few KiB shows up.
func BenchmarkParse10KiB(b *testing.B) { benchmarkParse(b, 10*1024) }
func BenchmarkParse1MiB(b *testing.B)  { benchmarkParse(b, 1024*1024) }

func largestStdFile(b *testing.B) string {
	b.Helper()
	var path string
	var size int64
	err := filepath.WalkDir("../../../std", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(p) != ".kg" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > size || info.Size() == size && (path == "" || p < path) {
			path, size = p, info.Size()
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	if path == "" {
		b.Fatal("no .kg file under std")
	}
	return path
}

func BenchmarkParseLargestStd(b *testing.B) {
	path := largestStdFile(b)
	src, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	start := cpuNanos()
	for b.Loop() {
		if syntax.Parse(token.NewFile(filepath.Base(path), src)).HasErrors() {
			b.FailNow()
		}
	}
	b.ReportMetric(float64(cpuNanos()-start)/float64(b.N), "cpu-ns/op")
}

func cpuNanos() int64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return ru.Utime.Nano() + ru.Stime.Nano()
}
