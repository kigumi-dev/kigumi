package sem

import "kigumi/internal/lang/token"

var cNoallocDeprecated = defineCode("W900", "noalloc-deprecated", "`noalloc` is deprecated; allocation is inferred, remove the modifier")

// warnDeprecatedNoalloc flags every `noalloc` outside std, which keeps using
// the modifier until its own migration.
func (r *Result) warnDeprecatedNoalloc() {
	for f := 1; f < len(r.Files); f++ {
		fi := &r.Files[f]
		if fi.Tree == nil || r.Packages[r.packageOf(FileID(f))].Std {
			continue
		}
		for _, tok := range fi.Tree.Toks {
			if tok.Kind != token.KwNoalloc {
				continue
			}
			if d, ok := r.diagSpan(FileID(f), tok.Span, cNoallocDeprecated); ok {
				r.emitDiag(FileID(f), d)
			}
		}
	}
}
