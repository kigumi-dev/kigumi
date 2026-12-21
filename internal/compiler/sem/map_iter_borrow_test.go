package sem_test

import (
	"strings"
	"testing"
)

const mapIterGood = `import map from std/map

type Counter = { mut n Int }

fn main() {
    let mut m = map.empty[String, Counter]()
    m.set("a", Counter { n: 1 })
    for (k, v) in &mut m {
        v.n += 1
        print "${k} ${v.n}"
    }
}
`

const mapIterBad = `import map from std/map

type Key = { mut n Int }
pure fn Key.equals(self, other: &Key) -> Bool { self.n == other.n }
pure fn Key.hash(self) -> u64 { self.n.toU64() || 0 }

fn main() {
    let mut m = map.empty[Key, Int]()
    m.set(Key { n: 1 }, 10)
    for (k, v) in &mut m {
        k.n += 100
        v += 1
    }
}
`

func TestMapMutableIterationBorrowsKeySharedAndValueMutably(t *testing.T) {
	t.Parallel()
	if got := checkBlocking(t, "", mapIterGood); got.HasErrors() {
		t.Fatalf("value mutation should check:\n%s", got.Render())
	}
	got := checkBlocking(t, "", mapIterBad)
	if !got.HasErrors() || !strings.Contains(got.Render(), "E701") || !strings.Contains(got.Render(), "immutable") {
		t.Fatalf("key mutation should be rejected as immutable:\n%s", got.Render())
	}
}
