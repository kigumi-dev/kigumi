package sem

import (
	"strings"

	"kigumi/internal/compiler/syntax"
)

const forElementWhat = "built from the `for` loop element "

// carrierHelps names, per position, why the value cannot go there and what the position can take instead.
var carrierHelps = []struct{ prefix, help string }{
	{"bound with `let mut`", "a mutable binding could later hold a borrow the checker no longer sees; bind it with an immutable `let`, or take the `Option` from a call that already returns it"},
	{"a `mut` parameter", "a parameter that can be reassigned could later hold a different borrow; declare it without `mut`"},
	{"assigned", "an assignment would swap the borrow it holds; make a new immutable `let` with the new value, or consume the value where it is produced"},
	{"captured by a closure", "a closure may outlive the borrow's owner; pass the value to the closure as a parameter, or match it before the closure and capture the owned result"},
	{"the result of `await`", "the borrow cannot be tied to what the awaited call borrowed; return an owned value from the async function, or clone the referent"},
	{"passed twice to one call", "two `&mut` borrows of one owner cannot be live at once; pass it once"},
	{"combined by `||`", "the fallback must borrow the same owner as the left side; use `match` to handle each case separately"},
	{forElementWhat, "the element borrow of a `for` loop ends with the iteration, so it cannot be returned or kept; loop over indexes and take `&xs[i]`, which stays tied to `xs`"},
	{"borrowed with `&`", "a borrow of a wrapper hides the borrow it holds; pass the wrapper itself, or match it first"},
	{"bound by `let` to anything", "an immutable `let` takes a call or a literal whose borrow owner is visible; initialise it with `Some(&x)` or a call, or consume the value with `match` or `if let` where it is produced"},
	{"put in another", "nesting a bound borrow in a new wrapper loses its owner; build the wrapper directly from `&x`, or pass the original wrapper on"},
	{"called", "a borrowing value is not callable; match it first"},
	{"the receiver of a method", "only the methods of `Option` and `Result` are known to keep the borrow tied to its owner; match the value first"},
	{"built from a borrow", "build it from `&x` of an owned local or a parameter, so the borrow's owner is visible"},
	{"used with an operator", "only `||` is allowed on such a value; match it first"},
}

const carrierDefaultHelp = "keep it in a parameter, in an immutable `let` bound to a call or a literal, or consume it at once with `match`, `if let`, `?`, `?.`, `||` or a method of the wrapper"

func (w *carrierCheck) report(n syntax.NodeID, t TypeID, what string) {
	help := carrierDefaultHelp
	for _, h := range carrierHelps {
		if strings.HasPrefix(what, h.prefix) {
			help = h.help
			break
		}
	}
	w.c.errAtHelp(n, help, cBorrowCarrier, t, what)
}
