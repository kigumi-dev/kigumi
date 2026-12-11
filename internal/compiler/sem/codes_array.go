package sem

// Diagnostic catalog, E2323-E2325 and E2332: the fixed-size array type and its literals.
var (
	cArrayTypeDecl        = defineCode("E2323", "array-type-decl", "only std/prelude declares the array type `[T; const N: usize]`, and only once")
	cArrayEmptyNoTyp      = defineCode("E2324", "array-literal-empty", "the empty array literal `[]` needs an expected type; annotate it, as in `let a: [Int; 0] = []`")
	cArrayLenTooLarge     = defineCode("E2332", "array-length-too-large", "the length {n} of a `[T; N]` is above the limit of {limit} elements, which no allocation can hold")
	cArrayLiteralNotArray = defineCode("E2325", "array-literal-not-array", "expected `{expected}`, but an array literal is a fixed-size `[T; N]`, not an `Array`")
)
