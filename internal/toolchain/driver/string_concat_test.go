package driver_test

import (
	"testing"
	"time"
)

const stringConcatSource = `type Label = {
    pub mut text String
}

pure fn join(a: String, b: String) -> String {
    a + b
}

pure fn borrowed(a: &String, b: &String) -> String {
    a + b
}

fn append(s: &mut String, tail: String) {
    *s += tail
}

fn shown(s: String) -> String {
    print s
    s
}

fn next(calls: &mut Int) -> usize {
    *calls += 1
    0
}

const PREFIX: String = "a" + ""
const TEXT: String = PREFIX + "β"
const EVALUATED: String = comptime join("c", "t")
let literal = comptime ("a" + "β")
let evaluated = comptime {
    let mut text = "x"
    text += "y"
    text + "z"
}
print "${TEXT} ${literal} ${EVALUATED} ${evaluated}"

let first = "a"
let second = "β"
let joined = first + second + "!"
print "${joined} ${first} ${second} ${borrowed(&first, &second)}"
print "${("" + first) == first} ${(first + "") == first} ${("a" + "\0").len()}"

let ordered = shown("left") + shown("right")
print ordered

let mut s = "a"
let sum = s + { s = "b"; s }
print "${sum} ${s}"
s = "a"
s += { s = "b"; s }
print s
s += s
append(&mut s, "!")
print s

let mut label = Label { text: "field" }
label.text += "!"
let mut parts = Array.of("x", "y")
let mut calls = 0
parts[next(&mut calls)] += { calls += 10; "z" }
print "${label.text} ${parts[0]} ${parts[1]} ${calls}"
`

const stringConcatOutput = "aβ aβ ct xyz\naβ! a β aβ\ntrue true 2\nleft\nright\nleftright\nab b\nab\nabab!\nfield! xz y 11\n"

func TestStringConcatOperatorsVM(t *testing.T) {
	t.Parallel()
	if got := runGeneratedVM(t, stringConcatSource, time.Minute); got != stringConcatOutput {
		t.Fatalf("got %q, want %q", got, stringConcatOutput)
	}
}

func TestStringConcatOperatorsAOT(t *testing.T) {
	t.Parallel()
	if got := runGeneratedAOT(t, stringConcatSource, time.Minute); got != stringConcatOutput {
		t.Fatalf("got %q, want %q", got, stringConcatOutput)
	}
}
