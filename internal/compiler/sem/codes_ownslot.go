package sem

// Diagnostic catalog, E153x: a borrow handed to a slot that owns what it holds.
var (
	cBorrowOwnedParam = defineCode("E1532", "borrow-owned-param", "a borrow cannot go to `{name}`, a parameter of `{name2}` declared `{type}`: a parameter declared that way is dropped by the callee, and this borrow has no count to give; declare the parameter `&T`, or pass a value the callee can own")
)
