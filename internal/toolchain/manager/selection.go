package manager

import (
	"encoding/json"
	stderrors "errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/sri"
	"kigumi/internal/toolchain/version"
)

const (
	selectionFormatVersion = 1
	selectionFileName      = "selection.json"
	selectionLocal         = "local"
	selectionCommit        = "commit"
)

type storedSelection struct {
	FormatVersion int    `json:"formatVersion"`
	Kind          string `json:"kind"`
	Commit        string `json:"commit,omitempty"`
}

// InstalledToolchain describes one verified compiler artifact in the toolchain store.
type InstalledToolchain struct {
	Commit   string
	Tag      string
	Release  string
	Compat   string
	Binary   string
	Current  bool
	Selected bool
}

// Choice is the result of an explicit toolchain update or switch.
type Choice struct {
	Auto    bool
	Local   bool
	Commit  string
	Tag     string
	Release string
	Compat  string
	Binary  string
}

// Label names the chosen compiler for command output.
func (c Choice) Label() string {
	if c.Commit == "" && c.Tag == "" && c.Release == "" {
		if c.Local {
			return "local " + compilerIdentity(version.Current())
		}
		if c.Auto {
			return "automatic toolchain selection"
		}
		return "local " + compilerIdentity(version.Current())
	}
	label := c.Release
	if c.Tag != "" && c.Tag != "v"+c.Release {
		if label != "" {
			label += " "
		}
		label += c.Tag
	}
	if label == "" {
		label = c.Commit
	} else if c.Commit != "" {
		label += " (" + c.Commit + ")"
	}
	if c.Local {
		return "local " + label
	}
	return label
}

func selectionPath(opts Options) (string, error) {
	root, err := opts.storeRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, selectionFileName), nil
}

func readSelection(opts Options) (storedSelection, bool, error) {
	path, err := selectionPath(opts)
	if err != nil {
		return storedSelection{}, false, err
	}
	data, err := os.ReadFile(path)
	if stderrors.Is(err, os.ErrNotExist) {
		return storedSelection{}, false, nil
	}
	if err != nil {
		return storedSelection{}, false, err
	}
	var sel storedSelection
	if err := json.Unmarshal(data, &sel); err != nil {
		return storedSelection{}, false, fmt.Errorf("parse toolchain selection: %w", err)
	}
	if sel.FormatVersion != selectionFormatVersion {
		return storedSelection{}, false, fmt.Errorf("unsupported toolchain selection format %d", sel.FormatVersion)
	}
	switch sel.Kind {
	case selectionLocal:
		sel.Commit = ""
	case selectionCommit:
		if !sri.ValidCommit(sel.Commit) {
			return storedSelection{}, false, fmt.Errorf("toolchain selection has invalid commit %q", sel.Commit)
		}
	default:
		return storedSelection{}, false, fmt.Errorf("unknown toolchain selection kind %q", sel.Kind)
	}
	return sel, true, nil
}

func writeSelection(opts Options, sel storedSelection) error {
	root, err := opts.storeRoot()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create toolchain store: %w", err)
	}
	data, err := json.MarshalIndent(sel, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, selectionFileName), append(data, '\n'), 0o644)
}

func removeSelection(opts Options) error {
	path, err := selectionPath(opts)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !stderrors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func releaseOfRef(ref buildRef) string {
	if release, ok := releaseFromTag(ref.Tag); ok {
		return release
	}
	if ref.Compat != "" {
		return ref.Compat + ".0"
	}
	return ""
}

func choiceFromRef(ref buildRef, local bool) Choice {
	return Choice{Local: local, Commit: ref.Commit, Tag: ref.Tag, Release: releaseOfRef(ref), Compat: ref.Compat}
}

// InstalledToolchains lists the verified compiler artifacts in the store.
func InstalledToolchains(opts Options) ([]InstalledToolchain, error) {
	root, err := opts.storeRoot()
	if err != nil {
		return nil, err
	}
	sel, hasSel, err := readSelection(opts)
	if err != nil {
		return nil, err
	}
	current := version.Current()
	var out []InstalledToolchain
	for _, m := range allInstalled(opts) {
		bin, stored, ok := readStored(root, m.Commit)
		if !ok {
			continue
		}
		ref := refFromStored(stored)
		out = append(out, InstalledToolchain{
			Commit:   m.Commit,
			Tag:      m.Tag,
			Release:  releaseOfRef(ref),
			Compat:   m.Compat,
			Binary:   bin,
			Current:  currentMatches(ref, current),
			Selected: hasSel && sel.Kind == selectionCommit && sel.Commit == m.Commit,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Tag != out[j].Tag {
			if out[i].Tag == "" {
				return false
			}
			if out[j].Tag == "" {
				return true
			}
			return module.CompareVersions(out[i].Tag, out[j].Tag) > 0
		}
		return out[i].Commit > out[j].Commit
	})
	return out, nil
}

// Switch resolves, installs, and persists an explicit toolchain selection. Use "auto" to clear it and "local" to
// disable automatic manifest selection.
func Switch(selector string, offline bool, opts Options) (Choice, error) {
	sel := strings.TrimSpace(selector)
	if sel == "" {
		return Choice{}, fmt.Errorf("toolchain selector is empty")
	}
	switch sel {
	case "auto":
		if err := removeSelection(opts); err != nil {
			return Choice{}, err
		}
		return Choice{Auto: true}, nil
	case selectionLocal:
		if err := writeSelection(opts, storedSelection{FormatVersion: selectionFormatVersion, Kind: selectionLocal}); err != nil {
			return Choice{}, err
		}
		return Choice{Local: true}, nil
	}
	current := version.Current()
	ref, local, err := resolveExplicit(sel, current, offline, opts)
	if err != nil {
		return Choice{}, err
	}
	if local {
		if err := writeSelection(opts, storedSelection{FormatVersion: selectionFormatVersion, Kind: selectionLocal}); err != nil {
			return Choice{}, err
		}
		return choiceFromRef(ref, true), nil
	}
	bin, err := ensureBuild(ref, offline, opts)
	if err != nil {
		return Choice{}, err
	}
	if err := writeSelection(opts, storedSelection{FormatVersion: selectionFormatVersion, Kind: selectionCommit, Commit: ref.Commit}); err != nil {
		return Choice{}, err
	}
	c := choiceFromRef(ref, false)
	c.Binary = bin
	return c, nil
}

// Update installs the newest suitable compiler (the latest release when no manifest is present) and selects it.
func Update(selector string, offline bool, opts Options) (Choice, error) {
	if strings.TrimSpace(selector) != "" {
		return Switch(selector, offline, opts)
	}
	current := version.Current()
	var ref buildRef
	var local bool
	haveRef := false
	manifest, hasManifest, err := opts.updateManifest()
	if err != nil {
		return Choice{}, err
	}
	if hasManifest {
		tc, ok, err := module.ReadToolchainForSelection(manifest)
		if err != nil {
			return Choice{}, err
		}
		ok = ok && tc.Kigumi.Version != ""
		if ok {
			if tc.Kigumi.Source != nil {
				ref, err = resolveManifest(tc, current, offline, opts)
				if err != nil {
					return Choice{}, err
				}
				haveRef = true
			} else if offline {
				r, found, err := refFromInstalledConstraint(tc.Kigumi.Version, opts)
				if err != nil {
					return Choice{}, err
				}
				if !found {
					return Choice{}, fmt.Errorf("no installed compiler satisfies %s and --offline forbids fetching one", tc.Kigumi.Version)
				}
				ref = r
				haveRef = true
			} else {
				entry, err := indexForConstraint(tc.Kigumi.Version, opts)
				if err != nil {
					return Choice{}, err
				}
				ref = refFromIndex(entry)
				haveRef = true
			}
		}
	}
	if !haveRef {
		var err error
		ref, local, err = resolveExplicit("release", current, offline, opts)
		if err != nil {
			return Choice{}, err
		}
	}
	if local {
		if err := removeSelection(opts); err != nil {
			return Choice{}, err
		}
		return Choice{Auto: true}, nil
	}
	if currentMatches(ref, current) {
		if err := removeSelection(opts); err != nil {
			return Choice{}, err
		}
		return choiceFromRef(ref, false), nil
	}
	bin, err := ensureBuild(ref, offline, opts)
	if err != nil {
		return Choice{}, err
	}
	if err := writeSelection(opts, storedSelection{FormatVersion: selectionFormatVersion, Kind: selectionCommit, Commit: ref.Commit}); err != nil {
		return Choice{}, err
	}
	c := choiceFromRef(ref, false)
	c.Binary = bin
	return c, nil
}
