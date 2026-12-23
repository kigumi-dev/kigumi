package sem

import (
	"runtime"
	"sync"
	"testing"
	"weak"
)

func TestUnitCacheSurvivesAPanickingBuild(t *testing.T) {
	var c unitsCache
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic did not reach the builder's caller")
			}
		}()
		c.get("k", func() *stdUnit { panic("boom") })
	}()
	if len(c.entries) != 0 {
		t.Fatalf("a failed build left %d entries", len(c.entries))
	}
	want := &stdUnit{key: "k"}
	if got := c.get("k", func() *stdUnit { return want }); got != want {
		t.Fatal("the key was not rebuilt after the panic")
	}
}

func TestUnitCacheWaitersRetryAfterAPanic(t *testing.T) {
	var c unitsCache
	started, release := make(chan struct{}), make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() { recover() }()
		c.get("k", func() *stdUnit {
			close(started)
			<-release
			panic("boom")
		})
	}()
	<-started
	want := &stdUnit{key: "k"}
	got := make(chan *stdUnit)
	go func() { got <- c.get("k", func() *stdUnit { return want }) }()
	close(release)
	wg.Wait()
	if u := <-got; u != want {
		t.Fatal("a waiter got no unit after the first build panicked")
	}
}

func TestUnitCacheDropsEvictedUnits(t *testing.T) {
	ConfigureStdUnit("", 1)
	defer ConfigureStdUnit("", 0)
	var c unitsCache
	first := &stdUnit{key: "a"}
	ref := weak.Make(first)
	c.get("a", func() *stdUnit { return first })
	first = nil
	c.get("b", func() *stdUnit { return &stdUnit{key: "b"} })
	runtime.GC()
	if ref.Value() != nil {
		t.Fatal("an evicted unit is still reachable from the cache")
	}
}
