package sem

// Diagnostic catalog, E630–E633: the prefix `*` that reads or writes the referent of a borrow.
var (
	cDerefNotBorrow   = defineCode("E630", "deref-not-borrow", "cannot dereference `{type}`, which is not a borrow; `*` reads through a `&T` or `&mut T`, so use the value itself")
	cDerefRawPointer  = defineCode("E631", "deref-raw-pointer", "dereferencing a raw pointer is not an expression here; inside `unsafe`, read and write through it with `std/ffi` (`ffi.readI32`, `ffi.readRecord`, `ffi.writeRecord` and the other `read*` / `write*` functions); `mem.volatileRead` / `mem.volatileWrite` are for memory-mapped registers")
	cDerefAssignPlace = defineCode("E632", "deref-assign-place", "`*` assigns only through a `&mut` parameter or local named directly; pass the borrow to a function that takes `&mut T` and assign through its parameter")
	cDerefBorrow      = defineCode("E633", "deref-borrow", "a borrow of `*{name}` through a `&mut` is not supported; pass `{name}` itself where a `&mut T` is wanted, which reborrows it, or borrow a copy of a Copy referent")
)
