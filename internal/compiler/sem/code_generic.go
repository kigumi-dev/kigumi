package sem

// E3xx: generics and conformance, then the E10xx const generic codes.
var (
	cConstraintUnsatisfied = defineCode("E300", "constraint-unsatisfied", "`{type}` does not satisfy `{constraint}`: {missing}")
	cInferUnresolved       = defineCode("E301", "infer-unresolved", "cannot infer type parameter `{name}`; write {hint}")
	cNomonoRecursion       = defineCode("E302", "nomono-recursion", "instantiation of `{f}` requires `{g}`: polymorphic recursion does not terminate")
	cParamNoMember         = defineCode("E303", "param-no-member", "`{param}` has no method `{name}`; add a constraint")
	cImplUnsatisfied       = defineCode("E304", "impl-unsatisfied", "`{type}` does not implement `{iface}`: {missing}")
	cImplGenericUnsat      = defineCode("E305", "impl-generic-unsatisfied", "`{type}` does not implement `{iface}` for every `{param}`: {missing}")
	cTypeOccurs            = defineCode("E306", "type-occurs", "infinite type: `{a}` occurs in `{b}`")
	cIfaceNotObjectSafe    = defineCode("E307", "iface-not-object-safe", "`{iface}` is not object-safe ({why}); use it as a constraint")
	cIfaceCoerceUnsat      = defineCode("E308", "iface-coerce-unsatisfied", "`{type}` does not implement `{iface}`: {missing}")

	cConstParamType       = defineCode("E1004", "const-param-type", "`{type}` cannot be a const parameter's type; use usize, a fixed-width integer, Int or Bool")
	cConstExprUnsupported = defineCode("E1005", "const-expr-unsupported", "const generic arguments must be a literal, a const declaration or another const parameter; expressions like `N + 1` are not supported yet")
	cConstArgKind         = defineCode("E1006", "const-arg-kind", "`{name}` expects {want} argument here, not {got}")
	cExportConstParam     = defineCode("E1007", "export-const-param", "`{name}` is exported to C and cannot have a const parameter")
)

var codeDetails = map[string]string{
	"W603": "`kigumi lint` reports `e.toX() || <literal>` where the fallback is dead or hides a negative index, one shape at a time. length: `x.len().toInt() || 0` cannot fail; write `x.count()`. index: a non-negative `Int` used as a `usize` index cannot fail, write `.toIndex()`; an unproven `.toUsize() || 0` in an index position reads element 0 for a negative value, so `.toIndex()` is the safer form (no automatic fix). narrowing: a value proven to fit the target (a mask, a remainder, a right shift) is converted with `.truncate[T]()`. guarded: an enclosing `if` already bounds the value, so say a misfit is a bug with `|| fail`. Only the length, index and narrowing rewrites keep the value and are applied by `kigumi lint --fix`.",
	"E301": "A parameter that appears only in an interface bound is inferred from the bounded type's witnesses, when they are unique and not generic.",
}
