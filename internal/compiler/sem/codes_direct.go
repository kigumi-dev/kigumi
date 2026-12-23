package sem

var (
	cInferredAllocBox  = defineCode("E1770", "inferred-alloc-box", "`{name}` is inferred not to allocate, yet handing `{type}` to a slot that holds a reference allocates a box for it here; the summary callers rely on is wrong, so report this")
	cInferredResultBox = defineCode("E1843", "inferred-alloc-result-box", "`{name}` is inferred not to allocate, yet the `{type}` this call returns through a function value or an interface arrives in a box allocated for it; the summary callers rely on is wrong, so report this")
)
