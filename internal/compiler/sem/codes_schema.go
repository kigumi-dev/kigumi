package sem

// Metadata schema nominal declaration (`@schema`), E1350-E1369.
var (
	cSchemaWrongTarget         = defineCode("E1350", "schema-wrong-target", "`@schema` applies to type declarations only")
	cSchemaDuplicate           = defineCode("E1351", "schema-duplicate", "duplicate `@schema` attribute")
	cSchemaBadArg              = defineCode("E1352", "schema-bad-arg", "`@schema` takes up to three literal arguments (repeatable: Bool, ordered: Bool, target: String)")
	cDerivableDuplicate        = defineCode("E1353", "derivable-duplicate", "duplicate `@derivable` attribute")
	cDerivableOutsideStd       = defineCode("E1354", "derivable-outside-std", "`@derivable` is reserved for std interfaces; implement the methods or ask for a derive rule")
	cSchemaUnknownTarget       = defineCode("E1355", "schema-unknown-target", "unknown metadata schema target `{target}`")
	cMetadataWrongTarget       = defineCode("E1356", "metadata-wrong-target", "metadata `{name}` targets {target}, not {position}")
	cMetadataUnsupportedTarget = defineCode("E1357", "metadata-unsupported-target", "metadata `{name}` is not supported on {position}")
	cMetadataOverloaded        = defineCode("E1358", "metadata-overloaded", "metadata function `{name}` has multiple overloads")
	cProvidesWrongTarget       = defineCode("E1359", "provides-wrong-target", "`@provides` applies to concrete type declarations only")
	cMetadataArgument          = defineCode("E1360", "metadata-argument", "metadata arguments must be constant values")
)
