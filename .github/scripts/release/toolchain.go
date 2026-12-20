package main

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const maxToolchainBytes = 512 << 20

var compatPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
var targetPartPattern = regexp.MustCompile(`^[a-z0-9]+$`)

type toolchainIdentity struct {
	Commit     string `json:"commit"`
	CommitTime string `json:"commitTime"`
	Compat     string `json:"compat"`
}

func (b toolchainIdentity) validate() error {
	if !ValidCommit(b.Commit) || !compatPattern.MatchString(b.Compat) {
		return fmt.Errorf("toolchain identity requires a full SRI commit and major.minor compat")
	}
	t, err := time.Parse(time.RFC3339, b.CommitTime)
	if err != nil || t.UTC().Format(time.RFC3339) != b.CommitTime {
		return fmt.Errorf("commitTime must be a UTC RFC3339 timestamp with whole seconds")
	}
	return nil
}

func (b toolchainIdentity) asset(t Target) string {
	date, _ := time.Parse(time.RFC3339, b.CommitTime)
	prefix := ""
	if commit, err := CommitHex(b.Commit); err == nil && len(commit) >= 12 {
		prefix = commit[:12]
	}
	return fmt.Sprintf("kigumi_%s-%s_%s.tar.gz", date.Format("20060102"), prefix, t.AssetSuffix())
}

type toolchainAsset struct {
	manifestAsset
	UnpackedSize int64  `json:"unpackedSize"`
	URL          string `json:"url,omitempty"`
}

type toolchainManifest struct {
	FormatVersion int `json:"formatVersion"`
	toolchainIdentity
	Tag     string           `json:"tag,omitempty"`
	Targets []string         `json:"targets"`
	Assets  []toolchainAsset `json:"assets"`
}

func makeToolchainManifest(dir string, identity toolchainIdentity, tag string, targets []Target) (toolchainManifest, error) {
	return makeToolchainManifestAt(dir, identity, tag, targets, "")
}

func makeToolchainManifestAt(dir string, identity toolchainIdentity, tag string, targets []Target, releaseBase string) (toolchainManifest, error) {
	m := toolchainManifest{FormatVersion: 3, toolchainIdentity: identity, Tag: tag}
	if releaseBase != "" {
		if !strings.HasPrefix(tag, "v") || !versionPattern.MatchString(strings.TrimPrefix(tag, "v")) {
			return m, fmt.Errorf("release-base-url requires a release tag")
		}
		if err := checkHTTPSURL(releaseBase); err != nil {
			return m, err
		}
		u, _ := url.Parse(releaseBase)
		if u.RawQuery != "" {
			return m, fmt.Errorf("release-base-url must not contain a query")
		}
	}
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
		archiveName, assetURL := name, ""
		if releaseBase != "" {
			archiveName = fmt.Sprintf("kigumi_%s_%s.tar.gz", strings.TrimPrefix(tag, "v"), target.AssetSuffix())
			assetURL, _ = url.JoinPath(releaseBase, archiveName)
		}
		file := filepath.Join(dir, archiveName)
		sum, size, err := hashFile(file)
		if err != nil {
			return m, err
		}
		if size <= 0 || size > maxToolchainBytes {
			return m, fmt.Errorf("invalid archive size for %s", name)
		}
		digest, err := sha256SRIFromHex(sum)
		if err != nil {
			return m, err
		}
		unpacked, err := toolchainBinarySize(file, target.BinaryName())
		if err != nil {
			return m, fmt.Errorf("%s: %w", name, err)
		}
		m.Targets = append(m.Targets, target.String())
		m.Assets = append(m.Assets, toolchainAsset{manifestAsset: manifestAsset{Name: name, SHA256: digest, Size: size}, UnpackedSize: unpacked, URL: assetURL})
	}
	sort.Strings(m.Targets)
	sort.Slice(m.Assets, func(i, j int) bool { return m.Assets[i].Name < m.Assets[j].Name })
	return m, nil
}

func runToolchainManifest(args []string) error {
	fs := newFlagSet("toolchain-manifest")
	dir := fs.String("dir", "dist", "directory containing binary archives")
	root := fs.String("root", ".", "source repository for compat")
	out := fs.String("out", "", "manifest output path")
	commit := fs.String("commit", "", "full source commit")
	stamp := fs.String("commit-time", "", "source committer timestamp, UTC RFC3339")
	tag := fs.String("tag", "", "optional release tag")
	releaseBase := fs.String("release-base-url", "", "HTTPS release download directory for existing tag-named archives")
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
	commitSRI, err := canonicalCommitSRI(*commit)
	if err != nil {
		return err
	}
	m, err := makeToolchainManifestAt(*dir, toolchainIdentity{commitSRI, *stamp, version.Toolchain}, *tag, targets, *releaseBase)
	if err != nil {
		return err
	}
	return writeJSONAtomic(*out, m)
}
