package sem

// Diagnostic catalog, 4xx inference/literals/lambdas, 5xx calls/overloads/
// methods, 6xx operators/index/pipeline/fallback, 7xx control flow and
// statements.
var (
	cTypeMismatch        = defineCode("E400", "type-mismatch", "expected `{expected}`, found `{actual}`")
	cBranchTypeMismatch  = defineCode("E401", "branch-type-mismatch", "branches have different types: `{a}` and `{b}`")
	cLiteralOutOfRange   = defineCode("E402", "literal-out-of-range", "`{lit}` does not fit `{type}`")
	cLiteralFloatIntoInt = defineCode("E403", "literal-float-into-int", "float literal `{lit}` cannot be `{type}`")
	cResultAlready       = defineCode("E404", "result-already", "`{type}` is already a `Result`; write `Ok(...)` or `Err(...)` explicitly")
	cNumericMixed        = defineCode("E405", "numeric-mixed", "`{a}` and `{b}` cannot be mixed; convert explicitly")
	cCharInvalid         = defineCode("E406", "char-invalid", "invalid character literal")
	cInterpolationType   = defineCode("E407", "interpolation-type", "cannot interpolate `{type}`; write `debug(&value)` for a rendering, or import `std/fmt` and call `.display()`")
	cShellInterpType     = defineCode("E408", "shell-interp-type", "`{type}` cannot be a shell argument; convert it to a `String` first")
	cLambdaArity         = defineCode("E409", "lambda-arity", "lambda takes {n} parameter{s}, `{type}` expects {m}")
	cLambdaParamAnnot    = defineCode("E410", "lambda-param-annotation", "parameter `{name}` needs a type annotation")
	cLambdaParamMismatch = defineCode("E411", "lambda-param-mismatch", "parameter `{name}` is `{a}`, expected `{b}`")
	cClosureCapturesRef  = defineCode("E412", "closure-captures-borrow", "closure cannot capture the borrow `{name}`")
	cClosureNotPlainFn   = defineCode("E413", "closure-not-plain-fn", "closure captures `{name}` ({why}) and cannot be a plain `fn`; use `F: Fn[...]`")
	cIfValueNeedsElse    = defineCode("E414", "if-value-needs-else", "`if` in value position needs `else`")
	cConditionNotBool    = defineCode("E415", "condition-not-bool", "condition must be `Bool`, found `{type}`")
	cMethodValueMoveOnly = defineCode("E416", "method-value-move-only", "cannot form a method value on move-only `{type}`; write a lambda")
	cIntrinsicNotValue   = defineCode("E419", "intrinsic-not-value", "`{name}` is a compiler intrinsic, not a value")
	cOverloadValueAmbig  = defineCode("E420", "overload-value-ambiguous", "`{name}` is overloaded; name the overload's type: annotate the parameter or use a typed `let`")
	cFnValueEffects      = defineCode("E421", "fn-value-effects", "`{actual}` cannot be used as `{expected}`: it is not declared `{mod}`")
	cClosureContract     = defineCode("E422", "closure-contract", "closure is not `{mod}` ({why}); under `pure`, a closure may write its own `&mut` parameter, or a `&mut` held inside its parameter, only when the call it is passed to lends a local of the enclosing fn, and neither that local nor the call's receiver and arguments may hold a `&mut` or be a place of a type-parameter type")
	cFnItemContract      = defineCode("E423", "fn-item-contract", "`{name}` is not `{mod}` ({why})")
	cVariantCtorValue    = defineCode("E424", "variant-ctor-value", "`{name}` needs a payload; write `(x) => {name}(x)`")
	cErrorNotConform     = defineCode("E425", "error-not-conform", "`{type}` does not conform to `Error` (no `fn message(self) -> String`)")
	cErrorNotSend        = defineCode("E427", "error-not-send", "`{type}` cannot be an `Error` because it is not `Send`; an `Error` travels with its `T!` to whichever thread awaits it, so it may hold only Send values")
	cOpenedEscape        = defineCode("E426", "opened-type-escape", "`{type}` names a type an `is` test opened, so it cannot leave that test's branch")

	cNotCallable         = defineCode("E500", "not-callable", "`{type}` is not callable")
	cCallArity           = defineCode("E501", "call-arity", "`{name}` expects {n} argument{s}, {m} given")
	cOverloadNoMatch     = defineCode("E502", "overload-no-match", "no overload of `{name}` takes ({types}); candidates: {list}")
	cOverloadAmbiguous   = defineCode("E503", "overload-ambiguous", "call to `{name}` is ambiguous: {list}; select one of the candidate declarations")
	cOverloadLambdaAnnot = defineCode("E504", "overload-lambda-annotate", "annotate the lambda parameters: `{name}` is overloaded")
	cVariadicMixed       = defineCode("E505", "variadic-spread-position", "a spread must be the last argument of a variadic call, after its fixed arguments")
	cSpreadNonVariadic   = defineCode("E506", "spread-non-variadic", "`{name}` is not variadic")
	cSpreadType          = defineCode("E507", "spread-type", "`...{e}` must be `Array[{T}]`, found `{type}`")
	cOrPatternBinding    = defineCode("E509", "or-pattern-binding", "`{name}` binds a name inside `|` alternatives; alternatives may only test")
	cVariantNoPayload    = defineCode("E508", "variant-no-payload", "`{name}` has no payload; write `{name}` without parentheses")
	cVariantArity        = defineCode("E522", "variant-arity", "`{name}` takes {n} payload value{s}, {m} given")
	cMemberNotFound      = defineCode("E510", "member-not-found", "`{type}` has no field or method `{name}`")
	cMethodNeedsCall     = defineCode("E511", "method-needs-call", "`{name}` is a method; call it: `{name}()`")
	cAssocIsMethod       = defineCode("E512", "assoc-is-method", "`{name}` is a method; call it on a value: `v.{name}()`")
	cFieldOnType         = defineCode("E513", "field-on-type", "`{name}` is a field; access it on a value")
	cMethodAsAssoc       = defineCode("E514", "method-as-assoc", "`{name}` is an associated function; call `{type}.{name}(...)`")
	cRecvNotMutable      = defineCode("E515", "recv-not-mutable", "`{name}` takes `mut self` but `{place}` is immutable; {fix}")
	cRecvTemporary       = defineCode("E516", "recv-temporary", "`{name}` takes `mut self` but the receiver is a temporary")
	cMoveOutOfBorrow     = defineCode("E517", "move-out-of-borrow", "cannot move `{type}` out of a borrow")
	cPanicCall           = defineCode("E2123", "panic-call", "`panic` is reserved for the std runtime and cannot be called from application code; report a failure the caller can handle with `fail`, `T!` or `?`, or stop deliberately with `unwrap`, `expect` or `test.assert`")
	cPanicArgs           = defineCode("E518", "panic-args", "`panic` takes at most one argument, a `String` message")
	cPrintArg            = defineCode("E519", "print-arg", "`{name}` takes one `String` argument")
	cOptMemberNotOption  = defineCode("E520", "opt-member-not-option", "`?.` needs an `Option` or a `Result` operand, found `{type}`")
	cNotSupportedYet     = defineCode("E521", "not-supported-yet", "{what} is not supported yet")

	cOperatorUndefined       = defineCode("E600", "operator-undefined", "no operator `{op}` for ({types})")
	cOperatorSpacingHint     = defineCode("E601", "operator-spacing-hint", "`{op}` is not defined; if you meant `{a} {op1} {op2}{b}`, add a space")
	cOperatorAmbiguous       = defineCode("E602", "operator-ambiguous", "operator `{op}` for ({types}) is defined by both `{a}` and `{b}`")
	cOperatorHasSelf         = defineCode("E603", "operator-has-self", "operators are associated functions without `self`")
	cOperatorArity           = defineCode("E604", "operator-arity", "operator `{op}` takes {n} operand{s}")
	cOperatorForeignOperand  = defineCode("E605", "operator-foreign-operands", "neither operand type of `{op}` is `{type}`")
	cOperatorPrimitive       = defineCode("E606", "operator-primitive", "operators on primitive types cannot be redefined")
	cOperatorReserved        = defineCode("E607", "operator-reserved", "`{op}` cannot be redefined")
	cUnaryMinusUnsigned      = defineCode("E608", "unary-minus-unsigned", "unary `-` on unsigned `{type}`")
	cShiftCountUsize         = defineCode("E609", "shift-count-usize", "shift count must be `usize`, found `{type}`")
	cEqUnsupported           = defineCode("E610", "eq-unsupported", "`==` is not defined for `{type}` (no `Eq`)")
	cOrdUnsupported          = defineCode("E611", "ord-unsupported", "`{op}` needs `Ord`; `{type}` has no `compareTo`")
	cCompoundResultType      = defineCode("E612", "compound-result-type", "`{op}` on (`{a}`, `{b}`) yields `{c}`, not `{a}`")
	cRangeOperands           = defineCode("E613", "range-operands", "range operands must be the same integer type")
	cNotIndexable            = defineCode("E614", "not-indexable", "`{type}` is not indexable")
	cIndexType               = defineCode("E615", "index-type", "index must be `usize` or `Range[usize]`, found `{type}`")
	cIndexCount              = defineCode("E616", "index-count", "indexing takes exactly one index")
	cIndexAssignUnsupported  = defineCode("E617", "index-assign-unsupported", "index assignment is only supported for `Array[T]`")
	cPipeNotCall             = defineCode("E618", "pipe-not-call", "right-hand side of `|>` must be a call, a function name or a lambda; the left operand becomes the first argument")
	cShellSplicePosition     = defineCode("E619", "shell-splice-position", "an Array[String] shell argument must be an unquoted word containing only its interpolation")
	cFallbackNotSupported    = defineCode("E621", "fallback-not-supported", "`{type}` is not a Fallback (no `fn branch(move self) -> Branch[V, R]`)")
	cFallbackArmArity        = defineCode("E622", "fallback-arm-arity", "fallback handler takes exactly one parameter")
	cFallbackArmParamType    = defineCode("E623", "fallback-arm-param-type", "fallback handler parameter is `{R}`, annotated `{type}`")
	cFallbackBranchAmbiguous = defineCode("E624", "fallback-branch-ambiguous", "`{type}` has more than one visible `branch` method; `||` needs exactly one")
	cFallbackBranchArity     = defineCode("E625", "fallback-branch-arity", "`branch` must take no arguments to be used by `||`")
	cFallbackBranchReceiver  = defineCode("E626", "fallback-branch-receiver", "`branch` must take `move self` to be used by `||`")
	cFallbackBranchAsync     = defineCode("E627", "fallback-branch-async", "`branch` must be synchronous to be used by `||`")
	cFallbackBranchHidden    = defineCode("E628", "fallback-branch-hidden", "`branch` must not take hidden witness or const arguments to be used by `||`")
	cFallbackBranchResult    = defineCode("E629", "fallback-branch-result", "`branch` returns `{type}`, not `Branch[V, R]` or `Option[V]`")

	cUnusedResult          = defineCode("E700", "unused-result", "unused `{type}`; use `?`, `||`, or `_ =`")
	cAssignImmutable       = defineCode("E701", "assign-immutable", "`{name}` is immutable; {fix}")
	cAssignImmutableField  = defineCode("E702", "assign-immutable-field", "field `{name}` is immutable; {fix}")
	cAssignNotPlace        = defineCode("E703", "assign-not-place", "cannot assign to this expression")
	cReturnMissingValue    = defineCode("E704", "return-missing-value", "`return` needs a value of type `{type}`")
	cBreakOutsideLoop      = defineCode("E705", "break-outside-loop", "`{kw}` outside a loop")
	cForString             = defineCode("E706", "for-string", "`String` is not iterable; choose `s.bytes()`, `s.chars()` or `text.graphemes(s)`")
	cNotIterable           = defineCode("E707", "not-iterable", "`{type}` is not iterable")
	cAllocatorScopeType    = defineCode("E708", "allocator-scope-type", "`allocator` needs an `AllocatorScope`, found `{type}`")
	cFailOutsideResult     = defineCode("E709", "fail-outside-result", "`fail` requires a `Result` return type; this returns `{type}`")
	cTryOnOption           = defineCode("E710", "try-on-option", "`?` needs a `Result`; use `|| fail ...` for an `Option`")
	cTryNotResult          = defineCode("E711", "try-not-result", "`?` needs a `Result`, found `{type}`")
	cTryOutsideResult      = defineCode("E712", "try-outside-result", "`?` requires a `Result` return type; this returns `{type}`")
	cTryErrorMismatch      = defineCode("E713", "try-error-mismatch", "cannot propagate `{e}` from a function returning `Result[_, {e2}]`")
	cTryInLambdaUnknownRet = defineCode("E714", "try-in-lambda-unknown-return", "`?` in a lambda needs a known return type")
	cCleanupControlFlow    = defineCode("E715", "cleanup-control-flow", "{what} is not allowed in a cleanup body")
	cDeferFailNoResult     = defineCode("E716", "defer-fail-outside-result", "`defer(fail)` in a function that cannot fail; it would never run, so use a plain `defer` or make the function return `T!`")
	cScalarCopyWrite       = defineCode("E2169", "scalar-copy-write", "assignment to `{name}` is lost: a binding from a `&mut` match holds a copy of the scalar; assign to {place} instead")
	cScalarCopyArg         = defineCode("E2170", "scalar-copy-arg", "`{name}` holds a copy of the scalar from a `&mut` match, so a callee's write through it is lost; pass {place} instead")
	cForLoopScalarMut      = defineCode("E717", "for-loop-scalar-mut", "cannot bind a mutable `{type}` element in a `for` loop; index the collection instead")
	cIterAmbiguous         = defineCode("E718", "iter-ambiguous", "`{type}` has more than one visible `iter` method; a `for` loop needs exactly one")
	cIterReceiver          = defineCode("E719", "iter-receiver", "`iter` must take `self` to be used by a `for` loop")
	cIterArity             = defineCode("E720", "iter-arity", "`iter` must take no arguments to be used by a `for` loop")
	cNextMissing           = defineCode("E721", "next-missing", "`{type}` has no visible `next` method; a `for` loop needs `fn next(mut self) -> Item?`")
	cNextAmbiguous         = defineCode("E722", "next-ambiguous", "`{type}` has more than one visible `next` method; a `for` loop needs exactly one")
	cNextReceiver          = defineCode("E723", "next-receiver", "`next` must take `mut self` to be used by a `for` loop")
	cNextArity             = defineCode("E724", "next-arity", "`next` must take no arguments to be used by a `for` loop")
	cNextResult            = defineCode("E725", "next-result", "`next` returns `{type}`, not an `Option`; a `for` loop needs `fn next(mut self) -> Item?`")
	cIterGeneric           = defineCode("E726", "iter-generic", "`{name}` has its own type parameters; a `for` loop cannot infer them")
	cIterBorrow            = defineCode("E727", "iter-borrow", "`{name}` returns a borrow `{type}`; a `for` loop needs an owned iterator")
	cIterBorrowedHead      = defineCode("E728", "iter-borrowed-head", "`for` over a borrow `{type}` with a user-defined `iter` is not supported yet; iterate the owned value")
	cIterItemBorrow        = defineCode("E729", "iter-item-borrow", "`next` returns the borrow `{type}` as its item; a `for` loop needs an owned or `Copy` item")

	// break-with-value.
	cBreakValueLoopKind = defineCode("E1010", "break-value-loop-kind", "`break` with a value is only allowed in a value-less `for { }` loop")

	// named arguments.
	cPositionalAfterNamed = defineCode("E1011", "positional-after-named", "positional argument after a named argument")
	cNamedArgUnknown      = defineCode("E1012", "named-arg-unknown", "`{fn}` has no parameter named `{name}`")
	cNamedArgDuplicate    = defineCode("E1013", "named-arg-duplicate", "argument `{name}` given more than once")
	cNamedArgOnFnValue    = defineCode("E1014", "named-arg-fn-value", "a `fn` value takes positional arguments only")

	// Named lifetimes.
	cLifetimeReturnAnnot  = defineCode("E1016", "lifetime-return-annotation", "a returned borrow needs a lifetime; annotate `&'a` here, or give the function exactly one reference parameter (the receiver counts first) to elide it")
	cLifetimeFieldAnnot   = defineCode("E1017", "lifetime-field-annotation", "a field cannot hold a borrow without a lifetime; add a lifetime parameter to this type, `['a]`, and write `&'a`")
	cLifetimeArgKind      = defineCode("E1018", "lifetime-arg-kind", "`{name}` expects {want} argument here, not {got}")
	cLifetimeUnresolved   = defineCode("E1019", "lifetime-unresolved", "undefined lifetime `{name}`")
	cLifetimeEscapes      = defineCode("E1020", "lifetime-escapes", "`{type}` carries a borrow and cannot be stored in {where}")
	cBorrowTypeArg        = defineCode("E2328", "borrow-type-arg", "type parameter `{param}` of `{host}` cannot be `{type}`: it holds an anonymous borrow, and a type parameter never does; pass the owned value, or a concrete `Option[&T]` or tuple parameter where a borrow is meant")
	cBorrowCallbackResult = defineCode("E2329", "borrow-callback-result", "type parameter `{param}` of `{host}` names the result of a callback taking a reference, and `{type}` keeps a borrow a callback signature cannot relate to that reference; return an owned value from the callback, or give its parameter the lifetime its result names, as in `fn(&View['a]) -> View['a]`")
	cBorrowOpaqueHolder   = defineCode("E2345", "borrow-opaque-holder", "type parameter `{param}` of `{host}` cannot be `{type}`: the body hands a reference to a function value next to a `{param}` argument, and `{type}` can keep it in a `&mut` place or a pending Future that outlives the referent; use a type that keeps no `&mut` or Future (an interface value counts: it may box a type holding a named-lifetime borrow or a Future), or hand the callee an owned value instead of a reference")

	// E1040/E1041 are raised by the MIR borrow checker, not here; declared in this
	// catalog so `kigumi explain` and the code range stay centralized.
	cLifetimeUntrackedCall   = defineCode("E1040", "lifetime-untracked-call", "a borrow returned through this call cannot be traced to an owner; give the callee's signature a named lifetime connecting its parameter to its return type")
	cLifetimeUntrackedReturn = defineCode("E1041", "lifetime-untracked-return", "a borrow returned here cannot be traced to the declared lifetime; its source must carry the same `'a` as this function's own return")
	// E1042 is raised here (explicitLifetimeOf), unlike its two neighbors.
	cLifetimeMultiArg = defineCode("E1042", "lifetime-multi-arg", "a borrow's source cannot be tracked when this type names more than one lifetime here; give it a single `'a` of its own, or take each lifetime as a separate parameter")

	// partial field move: a move out of a borrow reuses
	// cMoveOutOfBorrow (E517); index and Shared[T] get their own codes
	// (E1022/E1024).
	cMoveDropType   = defineCode("E1021", "move-drop-type", "cannot move `{name}` out of `{type}`, which defines a custom `drop`; add a `take`-style method that returns `{name}` instead")
	cMoveIndex      = defineCode("E1022", "move-index", "cannot move a value out of an index; clone the element instead")
	cMoveShared     = defineCode("E1024", "move-shared", "cannot move a value out of `{type}`; borrow its content instead")
	cMovePartialUse = defineCode("E1025", "move-partial-use", "`{name}` was moved out of `{owner}`; using the whole value needs it back")
	cIndexValueCopy = defineCode("E1050", "index-value-copy", "reading `{type}` out of an index by value needs `Copy`; borrow it with `&`, clone it, or take it with `.takeAt`")

	// Two `&mut` args taking the same scalar element box separate snapshots and
	// write back after the call, so a true alias would silently drop one write.
	cMutAliasArgs = defineCode("E1120", "mut-alias-args", "this `&mut` argument may target the same storage as an earlier `&mut` argument in this call; use indices the checker can prove differ, or restructure to one borrow")

	// Bound to a variable, a scalar &mut of an index/field has no base left
	// for build_call_fixup.go to write back to once it reaches a call.
	cMutPlaceEscape = defineCode("E1121", "mut-place-escape", "a mutable borrow of an array element or struct field cannot be stored in a variable; pass `&mut ...` directly as the call argument instead")

	cMutPlaceInWrapper = defineCode("E1124", "mut-place-in-wrapper", "a mutable borrow of an array element or struct field cannot go in an `Option`, `Result` or tuple; pass `&mut ...` directly as a `&mut T` argument instead")

	// An async call's box write-back would run before the callee's body
	// actually does (it runs later, at await), so build_call_fixup.go skips it.
	cMutPlaceAsyncArg = defineCode("E1122", "mut-place-async-arg", "a mutable borrow of an array element or struct field cannot be passed to an async call; copy the value to a local first, call with `&mut` on that local, and write it back after the call")

	// A `mut self`/`self` receiver borrows the whole place; a scalar &mut
	// argument rooted there boxes a snapshot the MIR checker can't trace back to it.
	cMutAliasSelfArg = defineCode("E1123", "mut-alias-self-arg", "this argument may target storage this call's receiver already mutates; compute it before the call, or restructure so the receiver and the argument do not overlap")

	// A cleanup body must not suspend.
	cCleanupAwait = defineCode("E1026", "cleanup-await", "`await` is not allowed in a cleanup body")

	// @unsafeGuarantee: a positive Copy/Send/Sync contract on a resource or
	// opaque type.
	cUnsafeGuaranteeDuplicateDirective = defineCode("E1070", "unsafe-guarantee-duplicate-directive", "at most one `@unsafeGuarantee` is allowed per declaration")
	cUnsafeGuaranteeDuplicateProperty  = defineCode("E1071", "unsafe-guarantee-duplicate-property", "`{prop}` is already guaranteed by this `@unsafeGuarantee`")
	cUnsafeGuaranteeWrongTarget        = defineCode("E1072", "unsafe-guarantee-wrong-target", "`@unsafeGuarantee` only applies to a `resource` or bodiless `type` declaration, or as `@unsafeGuarantee(pure)` to a `pure fn`")
	cUnsafeGuaranteeCopyResource       = defineCode("E1073", "unsafe-guarantee-copy-resource", "a `resource` type cannot guarantee `Copy`; it always moves")
	cUnsafeGuaranteeUnknownProperty    = defineCode("E1074", "unsafe-guarantee-unknown-property", "`{name}` is not a guarantee property; expected `Copy`, `Send` or `Sync`")
	cUnsafeGuaranteeUnknownParam       = defineCode("E1075", "unsafe-guarantee-unknown-param", "`{name}` is not a type parameter of `{type}`")
	cUnsafeGuaranteeNeedsSafetyDoc     = defineCode("W1076", "unsafe-guarantee-needs-safety-doc", "`@unsafeGuarantee` needs a doc comment line starting with `Safety:` explaining why the guarantee holds")
)
