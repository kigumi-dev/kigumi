package sem

import "kigumi/internal/compiler/syntax"

// legacyArrayName is the retired name of `[T; N]`; it is not kept as an alias, only recognized for a help.
const legacyArrayName = "FixedArray"

// legacyArrayType reports `FixedArray[T, N]` as the ordinary undefined name with a help naming `[T; N]`.
func (r *Result) legacyArrayType(f FileID, scope ScopeID, n syntax.NodeID) bool {
	t := r.tree(f)
	tp := t.View(n).AsTypePath()
	if tp.Path().Join(".") != legacyArrayName {
		return false
	}
	if _, _, ok := r.lookup(scope, legacyArrayName); ok {
		return false
	}
	elem, count := "T", "N"
	if args := tp.Args(); args.Valid() && args.Len() == 2 {
		elem, count = argText(t, args.At(0).ID(), elem), argText(t, args.At(1).ID(), count)
	}
	if d, ok := r.diagAt(f, tp.Path().ID(), cUnresolvedName, legacyArrayName); ok {
		r.emitDiag(f, d.WithHelp("the fixed-size array type is written `["+elem+"; "+count+"]`"))
	}
	return true
}

// argText is a one-token type argument as written, or fallback for anything longer.
func argText(t *syntax.Tree, n syntax.NodeID, fallback string) string {
	switch v := t.View(n); v.Kind() {
	case syntax.IntLit, syntax.BoolLit:
		return v.Tok().Text()
	case syntax.TypePath:
		if !v.AsTypePath().Args().Valid() {
			return v.AsTypePath().Path().Join(".")
		}
	}
	return fallback
}

// legacyArrayHelp is the help an expression naming `FixedArray` gets.
const legacyArrayHelp = "the fixed-size array type is written `[T; N]`; build one with `[value; N]` or `[a, b, c]`, or with the functions of std/array"
