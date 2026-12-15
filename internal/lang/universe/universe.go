// Package universe names every identifier the checker predeclares, so the checker and the header importer read one list.
package universe

import "strconv"

// Nil is rejected as a top-level name but is not declared in the universe.
const Nil = "nil"

var Primitives = []string{
	"Void", "Never", "Bool", "Char", "String", "Bytes",
	"i8", "i16", "i32", "i64", "i128", "u8", "u16", "u32", "u64", "u128", "usize", "isize", "f32", "f64",
}

var Aliases = []string{"Int", "Float", "byte"}

// Enum is a generic sum type with its variants in order.
type Enum struct {
	Name     string
	Params   []string
	Variants []Variant
}

// Variant's Payload indexes the enum's Params.
type Variant struct {
	Name    string
	Payload []int
}

var (
	Option = Enum{"Option", []string{"T"}, []Variant{{"Some", []int{0}}, {"None", nil}}}
	Result = Enum{"Result", []string{"T", "E"}, []Variant{{"Ok", []int{0}}, {"Err", []int{1}}}}
)

const (
	Array  = "Array"
	Future = "Future"
	Error  = "Error"
	Index  = "Index"
	Panic  = "panic"
)

var Constraints = []string{"Copy", "Send", "Sync", "Fn", "FnMut", "FnOnce"}

// The record types behind tuples exist for these arities.
const (
	TupleMin = 2
	TupleMax = 8
)

// TupleName is the record behind an n-ary tuple type, TupleMin <= n <= TupleMax.
func TupleName(n int) string { return "Tuple" + strconv.Itoa(n) }

// Names is every name above, including Nil.
func Names() []string {
	out := append([]string{Nil, Array, Future, Error, Index, Panic}, Primitives...)
	out = append(out, Aliases...)
	out = append(out, Constraints...)
	for _, e := range []Enum{Option, Result} {
		out = append(out, e.Name)
		for _, v := range e.Variants {
			out = append(out, v.Name)
		}
	}
	for n := TupleMin; n <= TupleMax; n++ {
		out = append(out, TupleName(n))
	}
	return out
}
