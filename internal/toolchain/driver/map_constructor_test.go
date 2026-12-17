package driver_test

import (
	"testing"
	"time"
)

const mapAssociatedConstructorSource = `import map from std/map

let mut named = map.Map.empty[String, Int]()
named.set("answer", 42)
let mut inferred: map.Map[Int, String] = map.Map.empty()
inferred.set(1, "one")
let fallible = map.Map.tryEmpty[Int, String]().unwrap()
let old = map.empty[Int, String]()
let oldFallible = map.tryEmpty[Int, String]().unwrap()
print "${named.get(&"answer").unwrap()} ${inferred.get(&1).unwrap()}"
print "${fallible.len()} ${old.len()} ${oldFallible.len()}"

let mut owned = map.Map.empty[Int, Array[Int]]()
owned.set(1, Array.of(2, 3))
let value = owned.take(&1).unwrap()
print "${value.len()} ${owned.len()}"
`

const mapAssociatedConstructorOutput = "42 one\n0 0 0\n2 0\n"

func TestMapAssociatedConstructorsVM(t *testing.T) {
	if got := runGeneratedVM(t, mapAssociatedConstructorSource, 30*time.Second); got != mapAssociatedConstructorOutput {
		t.Fatalf("stdout %q, want %q", got, mapAssociatedConstructorOutput)
	}
}

func TestMapAssociatedConstructorsNative(t *testing.T) {
	if got := runGeneratedAOT(t, mapAssociatedConstructorSource, 10*time.Second); got != mapAssociatedConstructorOutput {
		t.Fatalf("stdout %q, want %q", got, mapAssociatedConstructorOutput)
	}
}
