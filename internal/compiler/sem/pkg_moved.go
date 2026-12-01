package sem

var movedPackages = map[string]string{
	"std/cvm/tdx":    "`std/tee/tdx`",
	"std/cvm/snp":    "`std/tee/sev`",
	"std/cvm/cca":    "`std/tee/cca`",
	"std/cvm/attest": "`std/tee/tdx`, `std/tee/sev` and `std/tee/cca`, one per platform",
}
