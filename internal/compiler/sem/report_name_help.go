package sem

import "kigumi/internal/compiler/syntax"

func unresolvedNameHelp(name string) string {
	var path string
	switch name {
	case "Map":
		path = "std/map"
	case "Box", "Shared":
		path = "std/alloc"
	case "Host":
		path = "std/os"
	case "Task":
		path = "std/task"
	case "Unit":
		return "`Unit` was renamed to `Void`; write `()` for its value"
	default:
		return ""
	}
	return "add `import {" + name + "} from " + path + "`"
}

func (r *Result) errUnresolvedName(f FileID, n syntax.NodeID, name string) {
	if d, ok := r.diagAt(f, n, cUnresolvedName, name); ok {
		if help := unresolvedNameHelp(name); help != "" {
			d = d.WithHelp(help)
		}
		r.emitDiag(f, d)
	}
}
