package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

const maxToolchainBytes = 512 << 20

var fullCommitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var compatPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
var targetPartPattern = regexp.MustCompile(`^[a-z0-9]+$`)

type toolchainIdentity struct {
	Commit     string `json:"commit"`
	CommitTime string `json:"commitTime"`
	Compat     string `json:"compat"`
}

func (b toolchainIdentity) validate() error {
	if !fullCommitPattern.MatchString(b.Commit) || !compatPattern.MatchString(b.Compat) {
		return fmt.Errorf("toolchain identity requires a full SHA-1 commit and major.minor compat")
	}
	t, err := time.Parse(time.RFC3339, b.CommitTime)
	if err != nil || t.UTC().Format(time.RFC3339) != b.CommitTime {
		return fmt.Errorf("commitTime must be a UTC RFC3339 timestamp with whole seconds")
	}
	return nil
}

func (b toolchainIdentity) asset(t Target) string {
	date, _ := time.Parse(time.RFC3339, b.CommitTime)
	return fmt.Sprintf("kigumi_%s-%s_%s.tar.gz", date.Format("20060102"), b.Commit[:12], t.AssetSuffix())
}

type toolchainAsset struct {
	manifestAsset
	UnpackedSize int64 `json:"unpackedSize"`
}

type toolchainManifest struct {
	FormatVersion int `json:"formatVersion"`
	toolchainIdentity
	Tag     string           `json:"tag,omitempty"`
	Targets []string         `json:"targets"`
	Assets  []toolchainAsset `json:"assets"`
}

func makeToolchainManifest(dir string, identity toolchainIdentity, tag string, targets []Target) (toolchainManifest, error) {
	m := toolchainManifest{FormatVersion: 2, toolchainIdentity: identity, Tag: tag}
	if err := identity.validate(); err != nil {
		return m, err
	}
	if len(targets) == 0 {
		return m, fmt.Errorf("toolchain manifest requires at least one target")
	}
	seen := map[string]bool{}
	for _, target := range targets {
		if !targetPartPattern.MatchString(target.GOOS) || !targetPartPattern.MatchString(target.GOARCH) || seen[target.String()] {
			return m, fmt.Errorf("invalid or duplicate target %q", target.String())
		}
		seen[target.String()] = true
		name := identity.asset(target)
		file := filepath.Join(dir, name)
		sum, size, err := hashFile(file)
		if err != nil {
			return m, err
		}
		if size <= 0 || size > maxToolchainBytes {
			return m, fmt.Errorf("invalid archive size for %s", name)
		}
		unpacked, err := toolchainBinarySize(file, target.BinaryName())
		if err != nil {
			return m, fmt.Errorf("%s: %w", name, err)
		}
		m.Targets = append(m.Targets, target.String())
		m.Assets = append(m.Assets, toolchainAsset{manifestAsset{Name: name, SHA256: sum, Size: size}, unpacked})
	}
	sort.Strings(m.Targets)
	sort.Slice(m.Assets, func(i, j int) bool { return m.Assets[i].Name < m.Assets[j].Name })
	return m, nil
}

func runToolchainManifest(args []string) error {
	fs := newFlagSet("toolchain-manifest")
	dir := fs.String("dir", "dist", "directory containing build-named binary archives")
	root := fs.String("root", ".", "source repository for compat")
	out := fs.String("out", "", "manifest output path")
	commit := fs.String("commit", "", "full source commit")
	stamp := fs.String("commit-time", "", "source committer timestamp, UTC RFC3339")
	tag := fs.String("tag", "", "optional release tag")
	targetsFile := fs.String("targets-file", "targets.txt", "built target list")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *out == "" || fs.NArg() != 0 {
		return fmt.Errorf("toolchain-manifest requires --out and no positional arguments")
	}
	version, err := readVersion(*root)
	if err != nil {
		return err
	}
	if *tag != "" && *tag != version.Tag {
		return fmt.Errorf("tag %q does not match source tag %q", *tag, version.Tag)
	}
	targets, err := readTargets(*targetsFile)
	if err != nil {
		return err
	}
	m, err := makeToolchainManifest(*dir, toolchainIdentity{*commit, *stamp, version.Toolchain}, *tag, targets)
	if err != nil {
		return err
	}
	return writeJSONAtomic(*out, m)
}
