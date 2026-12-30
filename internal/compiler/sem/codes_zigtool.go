package sem

// Diagnostic catalog, E156x: zig-pin resolution, built directly against mod.kg like E994.
var (
	ZigMissing         = defineCode("E1560", "zig-missing", "KIGUMI_ZIG is set but zig {want} could not be resolved from it ({detail}); point it at a zig binary, or unset it to use the managed store")
	ZigVersionUnknown  = defineCode("E1561", "zig-version-unknown", "zig at {path} did not report its version ({detail}); zig {want} is required and a working zig is needed to build natively")
	ZigVersionMismatch = defineCode("E1562", "zig-version-mismatch", "zig at {path} reports version {got}, but {want} is required (the module pin, else the default); install that version, or point KIGUMI_ZIG at a zig that reports it")

	ZigOfflineUnresolved     = defineCode("E1563", "zig-offline-unresolved", "no managed zig {want} in the store and fetching is disabled (--offline); run once without --offline to fetch it, or point KIGUMI_ZIG at a zig that reports it")
	ZigFetchUnavailable      = defineCode("E1564", "zig-fetch-unavailable", "no managed zig {want} in the store, and installing it on demand failed ({detail}); check the download source and retry, or point KIGUMI_ZIG at a zig that reports it")
	ZigSourceBuildUnverified = defineCode("E1565", "zig-source-build-unverified", "zig built from source at {path} reports version {got}, not the requested {want}; the install was rejected")
)
