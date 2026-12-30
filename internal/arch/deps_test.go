// Package arch holds the repository-wide structure tests: the import layer
// table and the per-file line cap.
package arch_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const mod = "kigumi/internal/"

var allowed = map[string][]string{
	"compiler/mir/flow":             {"compiler/mir/ir"},
	"compiler/mir/ownership":        {"compiler/mir/ir", "compiler/mir/flow", "compiler/sem", "compiler/syntax", "lang/diag"},
	"compiler/mir/ownership/borrow": {"compiler/mir/ir", "compiler/mir/ownership", "compiler/mir/flow", "compiler/sem", "compiler/syntax", "lang/diag"},
	"compiler/mir/resource":         {"compiler/mir/ir", "compiler/mir/layout", "compiler/mir/ops", "compiler/sem", "lang/diag"},
	"compiler/mir/layout":           {"compiler/mir/ir", "compiler/sem"},
	"compiler/mir/instance":         {"compiler/mir/ir", "compiler/sem"},
	"compiler/mir/ir":               {"compiler/mir/ops", "compiler/sem", "compiler/syntax", "lang/diag"},
	"compiler/mir/ops":              {"compiler/sem", "lang/isr"},
	"compiler/mir/verify":           {"lang/diag", "compiler/syntax", "compiler/sem", "compiler/mir", "compiler/mir/flow", "compiler/mir/ir", "compiler/mir/ops", "compiler/mir/ownership", "compiler/mir/reach", "compiler/mir/instance"},
	"compiler/mir/plan":             {"lang/diag", "compiler/syntax", "compiler/sem", "compiler/mir", "compiler/mir/flow", "compiler/mir/ir", "compiler/mir/layout", "compiler/mir/mobility", "compiler/mir/ops", "compiler/mir/ownership", "compiler/mir/unwind", "compiler/mir/verify", "compiler/mir/instance"},
	"arch":                          {},
	"toolchain/native/object":       {},
	"toolchain/native/rtcache":      {},
	"toolchain/native/audit":        {"toolchain/config", "toolchain/native/object"},
	"toolchain/native/link":         {"toolchain/config", "toolchain/zig"},
	"toolchain/native/pkgconfig":    {"toolchain/module"},
	"toolchain/config":              {"lang/target", "toolchain/zig", "toolchain/zig/store"},
	"toolchain/module":              {"base/platform", "lang/token", "lang/diag", "lang/isr", "compiler/syntax", "toolchain/config", "toolchain/sri", "toolchain/version", "base/fsx"},
	"toolchain/workspace":           {"toolchain/config", "toolchain/module", "toolchain/version", "lang/token", "lang/diag"},
	"toolchain/workspace/release":   {"toolchain/config", "toolchain/module", "toolchain/module/acquire", "toolchain/module/vcs", "toolchain/workspace", "toolchain/version", "lang/token", "lang/diag"},
	"toolchain/module/acquire":      {"toolchain/config", "toolchain/module", "toolchain/module/vcs", "base/errors", "lang/diag"},
	"toolchain/module/locktest":     {"toolchain/module", "toolchain/sri"},
	"toolchain/module/vcs":          {"toolchain/module", "base/errors"},
	"toolchain/sri":                 {},
	"toolchain/manager":             {"toolchain/module", "toolchain/sri", "toolchain/version", "lang/diag"},
	"toolchain/version":             {"toolchain/sri", "toolchain/zig/store"},
	"toolchain/artifact":            {"base/fsx", "toolchain/contract/schema", "toolchain/buildgraph"},
	"toolchain/policy":              {"lang/diag"},
	"toolchain/catalog":             {"lang/token", "compiler/syntax", "compiler/sem", "toolchain/version", "base/errors"},
	"base/platform":                 {"lang/target"},
	"lang/target":                   {},
	"lang/universe":                 {},
	"toolchain/buildgraph":          {},
	"backend/vm/host/shell":         {"lang/token", "lang/diag", "compiler/syntax"},
	"backend/vm/host/net":           {},
	"devkit/semfixture":             {"lang/token", "compiler/syntax", "compiler/sem", "base/platform"},
	"devkit/mirfixture":             {"lang/token", "compiler/syntax", "compiler/sem", "compiler/mir", "compiler/mir/build", "compiler/mir/ir", "compiler/mir/ops", "compiler/mir/plan", "compiler/mir/verify", "devkit/fixture", "devkit/semfixture", "toolchain/contract/schema"},
	"lang/token":                    {},
	"lang/diag":                     {"lang/token"},
	"lang/isr":                      {},
	"compiler/syntax":               {"lang/token", "lang/diag"},
	"compiler/printer":              {"lang/token", "compiler/syntax"},
	"compiler/sem/asmtable":         {},
	"compiler/sem":                  {"lang/token", "lang/diag", "lang/isr", "lang/universe", "compiler/syntax", "compiler/sem/asmtable"},
	"compiler/hir":                  {"lang/token", "lang/diag", "compiler/syntax", "compiler/sem"},
	"compiler/mir":                  {"lang/diag", "compiler/syntax", "compiler/sem", "compiler/mir/ops", "compiler/mir/ir", "compiler/mir/resource", "compiler/mir/ownership", "compiler/mir/reach", "compiler/mir/unwind", "compiler/mir/instance"},
	"compiler/mir/reach":            {"compiler/mir/ir", "compiler/mir/ops", "compiler/sem", "compiler/syntax", "compiler/mir/instance"},
	"compiler/mir/unwind":           {"compiler/mir/ir", "compiler/mir/flow", "compiler/sem"},
	"compiler/mir/mobility":         {"lang/diag", "compiler/syntax", "compiler/sem", "compiler/mir", "compiler/mir/flow", "compiler/mir/ir", "compiler/mir/ops"},
	"compiler/mir/build":            {"lang/diag", "compiler/syntax", "compiler/sem", "compiler/hir", "compiler/mir", "compiler/mir/ir", "compiler/mir/mobility", "compiler/mir/ops", "compiler/mir/ownership", "compiler/mir/ownership/borrow", "compiler/mir/reach"},
	"backend/llgen":                 {"lang/token", "lang/diag", "lang/target", "compiler/syntax", "compiler/sem", "compiler/mir", "compiler/sem/asmtable", "compiler/mir/ops", "compiler/mir/ir", "compiler/mir/layout", "compiler/mir/ownership", "compiler/mir/reach", "compiler/mir/unwind", "backend/llgen/ir", "backend/llgen/runtimegen", "compiler/mir/instance"},
	"backend/llgen/ir":              {},
	"backend/llgen/runtimegen":      {"lang/target"},
	"base/hashkey":                  {},
	"toolchain/zig":                 {"toolchain/zig/store"},
	"toolchain/zig/store":           {},
	"toolchain/zig/fetch":           {"toolchain/zig/store"},
	"devkit/zigrelease":             {"toolchain/zig/fetch"},
	"interop/cheader":               {"toolchain/zig", "lang/target", "lang/universe"},
	"devkit/fixture":                {},
	"devkit/pty":                    {},
	"tooling/repl":                  {},
	"devkit/hosttool":               {"toolchain/zig/store"},
	"devkit/audit":                  {"devkit/fixture", "devkit/hosttool", "compiler/syntax", "lang/token"},
	"devkit/bench":                  {"toolchain/version", "devkit/hosttool"},
	"backend/vm":                    {"lang/token", "lang/diag", "compiler/syntax", "compiler/sem", "compiler/mir", "backend/vm/host/shell", "toolchain/buildgraph", "backend/vm/host/net", "base/hashkey", "compiler/mir/ops", "compiler/mir/ir", "compiler/mir/instance"},
	"toolchain/driver":              {"lang/token", "lang/diag", "lang/isr", "compiler/syntax", "compiler/printer", "compiler/sem", "compiler/mir", "backend/llgen", "backend/vm", "toolchain/buildgraph", "toolchain/version", "toolchain/sri", "base/platform", "interop/cheader", "toolchain/contract/schema", "toolchain/zig", "toolchain/zig/store", "toolchain/zig/fetch", "toolchain/policy", "toolchain/config", "toolchain/native/audit", "toolchain/native/object", "compiler/mir/ops", "compiler/mir/ir", "compiler/mir/resource", "compiler/mir/build", "compiler/mir/plan", "compiler/mir/reach", "compiler/mir/verify", "toolchain/artifact", "toolchain/module", "toolchain/native/link", "toolchain/native/pkgconfig", "toolchain/native/rtcache", "toolchain/workspace"},
	"tooling/lsp":                   {"lang/token", "lang/diag", "compiler/syntax", "compiler/sem", "toolchain/driver", "base/errors", "toolchain/version", "toolchain/config", "toolchain/module", "toolchain/workspace"},
	"base/errors":                   {},
	"base/fsx":                      {},
	"cli/color":                     {},
	"cli/exit":                      {"base/errors", "cli/color", "lang/diag"},
	"cli/session":                   {"cli/color", "cli/exit", "toolchain/driver", "toolchain/manager", "base/errors", "toolchain/policy", "toolchain/config", "toolchain/module", "lang/diag", "toolchain/workspace"},
	"cli/ops":                       {"cli/exit", "cli/session", "base/errors", "base/fsx", "lang/diag", "toolchain/driver", "toolchain/manager", "toolchain/module", "toolchain/module/acquire", "toolchain/module/vcs", "toolchain/policy", "toolchain/version", "toolchain/workspace"},
	"cli/clitest":                   {"cli", "cli/exit", "cli/session", "toolchain/module"},
	"cli/cmd/parse":                 {"cli/session", "cli/exit", "toolchain/driver", "base/errors"},
	"cli/cmd/fmt":                   {"cli/session", "cli/exit", "toolchain/driver", "base/errors", "base/fsx", "toolchain/module", "cli/ops"},
	"cli/cmd/check":                 {"cli/session", "cli/exit", "toolchain/driver", "base/errors", "toolchain/policy", "lang/diag", "toolchain/workspace", "cli/ops"},
	"cli/cmd/run":                   {"cli/session", "cli/exit", "toolchain/driver", "base/errors"},
	"cli/cmd/repl":                  {"cli/session", "cli/exit", "toolchain/driver", "backend/vm", "compiler/syntax", "tooling/repl", "toolchain/config"},
	"cli/cmd/test":                  {"cli/session", "cli/exit", "toolchain/driver", "base/errors", "toolchain/workspace", "cli/ops"},
	"cli/cmd/build":                 {"cli/session", "cli/exit", "toolchain/driver", "base/errors", "toolchain/contract/schema", "toolchain/policy", "cli/ops", "lang/diag"},
	"cli/cmd/lsp":                   {"cli/session", "base/errors", "tooling/lsp"},
	"cli/cmd/doc":                   {"cli/session", "cli/exit", "tooling/doc", "toolchain/driver", "base/errors"},
	"cli/cmd/schema":                {"cli/session", "cli/exit", "tooling/doc", "toolchain/driver", "base/errors", "toolchain/catalog"},
	"cli/cmd/version":               {"cli/session", "toolchain/version"},
	"cli/cmd/doctor":                {"cli/session", "cli/exit", "toolchain/driver", "base/errors", "toolchain/version", "toolchain/zig", "toolchain/module", "toolchain/catalog"},
	"cli/cmd/explain":               {"cli/session", "cli/exit", "toolchain/driver", "base/errors", "compiler/sem", "toolchain/artifact"},
	"cli/cmd/workspace":             {"toolchain/artifact", "toolchain/workspace/release", "toolchain/driver", "toolchain/policy", "toolchain/config", "toolchain/version", "toolchain/module/vcs", "cli/session", "cli/cmd/get", "toolchain/module", "toolchain/workspace", "cli/cmd/check", "cli/cmd/test", "cli/cmd/fmt", "cli/ops"},
	"cli/cmd/get":                   {"cli/session", "cli/exit", "base/errors", "toolchain/module", "toolchain/module/vcs", "toolchain/module/acquire", "toolchain/workspace", "cli/ops"},
	"cli/cmd/mod":                   {"base/errors", "base/fsx", "cli/exit", "cli/session", "toolchain/driver", "toolchain/module", "toolchain/native/pkgconfig", "toolchain/version"},
	"cli/cmd/toolchain":             {"cli/session", "toolchain/manager", "toolchain/version"},
	"cli/cmd/expand":                {"cli/session", "cli/exit", "toolchain/driver", "toolchain/contract/schema", "toolchain/version", "base/errors"},
	"cli/cmd/lint":                  {"base/errors", "base/fsx", "cli/exit", "cli/session", "compiler/sem", "lang/diag", "toolchain/driver"},
	"cli/cmd/emit":                  {"cli/session", "cli/exit", "toolchain/driver", "toolchain/contract/schema", "toolchain/version", "compiler/sem", "base/errors"},
	"toolchain/contract/schema":     {"lang/token", "lang/diag", "compiler/syntax", "compiler/sem", "toolchain/version", "base/platform"},
	"tooling/doc":                   {"lang/token", "lang/diag", "compiler/syntax", "compiler/sem", "toolchain/driver", "base/errors", "toolchain/version", "toolchain/contract/schema", "base/fsx"},
	"cli":                           {"toolchain/version", "cli/cmd/build", "cli/cmd/check", "cli/cmd/doc", "cli/cmd/doctor", "cli/cmd/fmt", "cli/cmd/get", "cli/cmd/lsp", "cli/cmd/mod", "cli/cmd/parse", "cli/cmd/run", "cli/cmd/repl", "cli/cmd/schema", "cli/cmd/test", "cli/cmd/toolchain", "cli/exit", "base/errors", "cli/cmd/explain", "cli/session", "lang/diag", "cli/cmd/expand", "cli/cmd/emit", "cli/cmd/lint", "cli/cmd/version", "cli/cmd/workspace"},
}

func TestDependencyDAG(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}}{{range .Imports}} {{.}}{{end}}`, "kigumi/internal/...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		pkg := strings.TrimPrefix(fields[0], mod)
		ok, known := allowed[pkg]
		if !known {
			t.Errorf("%s は層表にない(internal/arch/deps_test.go の層表を更新せよ)", pkg)
			continue
		}
		for _, imp := range fields[1:] {
			name, internal := strings.CutPrefix(imp, mod)
			if !internal {
				continue
			}
			if !slices.Contains(ok, name) {
				t.Errorf("%s は %s をimportできない(層表を見よ)", pkg, name)
			}
		}
	}
}
