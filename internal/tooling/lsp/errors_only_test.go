package lsp_test

import "go.lsp.dev/protocol"

func errorsOf(p *protocol.PublishDiagnosticsParams) []protocol.Diagnostic {
	var out []protocol.Diagnostic
	if p == nil {
		return out
	}
	for _, d := range p.Diagnostics {
		if d.Severity == protocol.DiagnosticSeverityError {
			out = append(out, d)
		}
	}
	return out
}
