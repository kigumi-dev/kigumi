package mod

import (
	"encoding/json"
	"fmt"

	"kigumi/internal/base/errors"
	"kigumi/internal/cli/exit"
	"kigumi/internal/cli/session"
	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/version"
)

type manifestJSON struct {
	FormatVersion int                   `json:"formatVersion"`
	Toolchain     version.Provenance    `json:"toolchain"`
	Name          string                `json:"name"`
	Kigumi        string                `json:"kigumi"`
	KigumiSource  *sourceJSON           `json:"kigumiSource,omitempty"`
	Zig           string                `json:"zig,omitempty"`
	Requires      []requireJSON         `json:"requires"`
	Links         []module.Link         `json:"links"`
	Native        []nativeJSON          `json:"native"`
	Sources       []module.NativeSource `json:"sources"`
	Headers       []headerJSON          `json:"headers"`
	Local         map[string]string     `json:"local"`
	Lock          map[string]lockJSON   `json:"lock"`
}

type nativeJSON struct {
	Package string   `json:"package,omitempty"`
	When    string   `json:"when,omitempty"`
	Sysroot string   `json:"sysroot,omitempty"`
	Include []string `json:"include,omitempty"`
	Define  []string `json:"define,omitempty"`
	CFlags  []string `json:"cflags,omitempty"`
	LDFlags []string `json:"ldflags,omitempty"`
}

type headerJSON struct {
	Path    string   `json:"path"`
	Package string   `json:"package,omitempty"`
	When    string   `json:"when,omitempty"`
	Sysroot string   `json:"sysroot,omitempty"`
	Alloc   string   `json:"alloc,omitempty"`
	Include []string `json:"include,omitempty"`
	Define  []string `json:"define,omitempty"`
}

type sourceJSON struct {
	Repo   string `json:"repo"`
	Tag    string `json:"tag,omitempty"`
	Commit string `json:"commit,omitempty"`
}

type requireJSON struct {
	Name    string `json:"name"`
	Alias   string `json:"alias,omitempty"`
	Version string `json:"version"`
	URL     string `json:"url,omitempty"`
}

type lockJSON struct {
	Name    string `json:"name,omitempty"`
	Alias   string `json:"alias,omitempty"`
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
	Hash    string `json:"hash"`
}

// runJSON prints mod.kg and mod.lock.kg as one JSON document for tools that do not parse Kigumi.
func runJSON(io session.IO, opts options) error {
	mf, ok, err := module.ReadModFile(opts.root)
	if err != nil {
		return errors.WrapErr(err, "read manifest")
	}
	if !ok {
		return &exit.ValueError{Err: errors.NewErrf("%s has no %s", opts.root, module.ManifestName)}
	}
	lock, err := module.ReadLock(opts.root)
	if err != nil {
		return errors.WrapErr(err, "read lock")
	}
	local, err := opts.session.ReadLocal(opts.root)
	if err != nil {
		return errors.WrapErr(err, "read local overrides")
	}
	out := manifestJSON{FormatVersion: version.ModJSONFormatVersion, Toolchain: version.Current(), Name: mf.Name, Kigumi: mf.KigumiVersion(), Zig: mf.ZigVersion(), Requires: []requireJSON{}, Links: mf.Links, Native: []nativeJSON{}, Sources: mf.Sources, Headers: []headerJSON{}, Local: local.Replaces, Lock: map[string]lockJSON{}}
	if src := mf.Toolchain.Kigumi.Source; src != nil {
		out.KigumiSource = &sourceJSON{Repo: src.Repo, Tag: src.Tag, Commit: src.Commit}
	}
	for _, r := range mf.Requires {
		out.Requires = append(out.Requires, requireJSON{Name: r.Name, Alias: r.Alias, Version: r.Version, URL: r.URL})
	}
	for _, n := range mf.Native {
		out.Native = append(out.Native, nativeJSON{Package: n.Package, When: n.When, Sysroot: n.Sysroot, Include: n.Include, Define: n.Define, CFlags: n.CFlags, LDFlags: n.LDFlags})
	}
	for _, h := range mf.Headers {
		out.Headers = append(out.Headers, headerJSON{Path: h.Path, Package: h.Package, When: h.When, Sysroot: h.Sysroot, Alloc: h.Alloc, Include: h.Include, Define: h.Define})
	}
	for name, e := range lock.Entries {
		out.Lock[name] = lockJSON{Name: e.Name, Alias: e.Alias, Version: e.Version, Commit: e.Commit, Hash: e.Hash}
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(io.Out, string(data)); err != nil {
		return err
	}
	return nil
}
