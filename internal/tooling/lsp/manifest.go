package lsp

import (
	"os"
	"path/filepath"
	"strings"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	"kigumi/internal/toolchain/driver"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/workspace"
)

// manifestDiagnostics validates an open manifest or descriptor buffer. The
// module itself is still loaded from the saved file, so a broken manifest
// shows its own errors while the last good one keeps dependencies resolved.
func (s *Server) manifestDiagnostics(u uri.URI) []protocol.Diagnostic {
	path := uriToPath(u)
	text, open := s.docs[u]
	if !open {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		text = string(b)
	}
	f := token.NewFile(filepath.Base(path), []byte(text))
	var ds []diag.Diagnostic
	switch {
	case f.Name == module.WorkspaceFileName:
		var manifest workspace.Manifest
		manifest, ds = workspace.Parse(f)
		if len(ds) == 0 {
			_, ds = workspace.Members(filepath.Dir(path), manifest)
		}
	case f.Name == module.LocalName:
		_, ds = module.ParseLocal(f, filepath.Dir(path))
	case strings.HasSuffix(f.Name, ".lock.kg"):
		if _, err := module.DecodeLock(f.Name, module.LockKindModule, f.Src); err != nil {
			ds = []diag.Diagnostic{diag.Errorf(diag.Location{}, err.Error())}
		}
	case f.Name == module.FrameworkFileName:
		_, ds = driver.ParseFrameworkFile(f)
	default:
		var mf module.ModFile
		mf, ds = module.ParseModFile(f)
		if len(ds) == 0 {
			if err := driver.ValidateNativePackages(filepath.Dir(path), mf); err != nil {
				ds = append(ds, diag.Errorf(diag.Location{}, err.Error()))
			}
		}
	}
	out := []protocol.Diagnostic{}
	for _, d := range ds {
		out = append(out, s.toDiagnostic(nil, f, d))
	}
	return out
}
