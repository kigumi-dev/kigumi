package driver

import (
	"kigumi/internal/compiler/printer"
	"kigumi/internal/compiler/syntax"
)

// FormatType renders one type node on a single line in canonical form, without comments.
func FormatType(t *syntax.Tree, id syntax.NodeID) string { return printer.PrintType(t, id) }
