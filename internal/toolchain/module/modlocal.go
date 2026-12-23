package module

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"kigumi/internal/lang/diag"
	"kigumi/internal/lang/token"
	buildconfig "kigumi/internal/toolchain/config"
)

// LocalName holds the developer's Replace records. It is looked up from
// the module root upwards and only the nearest one counts, so a published
// module can never redirect its users.
const LocalName = "mod.local.kg"

var localFields = map[string][]string{"Replace": {"name", "alias", "path"}}

// Local is a parsed mod.local.kg: replaced module names mapped to absolute
// directories. A Replace with an alias is keyed by that alias, so two
// aliased versions of one module can be replaced independently; a Replace
// without one keeps its name key and applies to any Require of that name.
// Provenance carries the same keys mapped to "file:line" of the Replace
// record, for release-mode diagnostics. Vendor and Vendored describe the
// root's vendor directory when WithVendor attached one.
type Local struct {
	File       string
	Replaces   map[string]string
	Provenance map[string]string
	Vendor     string
	Vendored   map[string]VendorEntry
}

// Replacement resolves the local directory for r: an alias-specific Replace
// wins, then a plain name Replace, preserving the behavior of a manifest
// written before aliases existed.
func (l Local) Replacement(r Require) (string, bool) {
	if p, ok := l.Replaces[r.Key()]; ok {
		return p, true
	}
	if r.Alias != "" {
		if p, ok := l.Replaces[r.Name]; ok {
			return p, true
		}
	}
	return "", false
}

// WithVendor attaches root's vendor tree, when it has one, so dependency
// resolution reads `vendor/<module path>` instead of the cache. A tree
// without vendor/modules.txt is not ours and is ignored.
func (l Local) WithVendor(root string) (Local, error) {
	v, ok, err := ReadVendor(root)
	if err != nil || !ok {
		return l, err
	}
	l.Vendor, l.Vendored = v.Dir, v.Entries
	return l, nil
}

// ReadLocal finds the nearest mod.local.kg at or above dir.
func ReadLocal(o buildconfig.CompilerOptions, dir string) (Local, error) {
	// A relative dir would stop the walk at "." before reaching any parent.
	if abs, err := o.Abs(dir); err == nil {
		dir = abs
	}
	// Walk the real path, so opening a module through a symlink resolves the
	// same file as its target instead of the symlink's lexical parent.
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		path := filepath.Join(d, LocalName)
		src, ok, err := readFileMaybe(path)
		if err != nil {
			return Local{}, err
		}
		if ok {
			f := token.NewFile(LocalName, src)
			lc, ds := ParseLocal(f, d)
			if len(ds) > 0 {
				return lc, fmt.Errorf("%s: %s", diag.ShortPath(path), diag.RenderAll(f, ds[:1]))
			}
			lc.File = path
			for name, loc := range lc.Provenance {
				lc.Provenance[name] = path + strings.TrimPrefix(loc, f.Name)
			}
			return lc, nil
		}
		if filepath.Dir(d) == d {
			return Local{Replaces: map[string]string{}}, nil
		}
	}
}

// ParseLocal decodes Replace records; paths are resolved against dir.
func ParseLocal(f *token.File, dir string) (Local, []diag.Diagnostic) {
	lc := Local{Replaces: map[string]string{}, Provenance: map[string]string{}}
	recs, ds := ParseRecords(f, localFields)
	for _, r := range recs {
		name, alias, p := r.Fields["name"], r.Fields["alias"], r.Fields["path"]
		if err := ValidModuleName(name); err != nil {
			ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, err.Error()))
			continue
		}
		if alias != "" {
			if err := ValidAlias(alias); err != nil {
				ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, err.Error()))
				continue
			}
		}
		key := alias
		if key == "" {
			key = name
		}
		if _, dup := lc.Replaces[key]; dup {
			ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, fmt.Sprintf("%s is replaced twice", key)))
			continue
		}
		if p == "" {
			ds = append(ds, diag.Errorf(diag.Location{Span: r.Span}, "Replace needs a path"))
			continue
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		lc.Replaces[key] = p
		lc.Provenance[key] = f.Name + ":" + strconv.Itoa(f.Line(r.Span.Start))
	}
	return lc, ds
}
