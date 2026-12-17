package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type toolchainIndexEntry struct {
	toolchainIdentity
	Tag            string   `json:"tag,omitempty"`
	ManifestURL    string   `json:"manifestUrl"`
	ManifestSHA256 string   `json:"manifestSha256"`
	Platforms      []string `json:"platforms"`
}

type toolchainIndex struct {
	FormatVersion int                   `json:"formatVersion"`
	Builds        []toolchainIndexEntry `json:"builds"`
}

func (entry toolchainIndexEntry) validate() error {
	if err := entry.toolchainIdentity.validate(); err != nil {
		return err
	}
	u, err := url.Parse(entry.ManifestURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("manifestUrl must be an HTTPS URL without credentials or fragment")
	}
	if !digestPattern.MatchString(entry.ManifestSHA256) || len(entry.Platforms) == 0 {
		return fmt.Errorf("index entry requires a manifest SHA256 and platforms")
	}
	seen := map[string]bool{}
	for _, platform := range entry.Platforms {
		parts := strings.Split(platform, "_")
		if len(parts) != 2 || !targetPartPattern.MatchString(parts[0]) || !targetPartPattern.MatchString(parts[1]) || seen[platform] {
			return fmt.Errorf("invalid or duplicate platform %q", platform)
		}
		seen[platform] = true
	}
	return nil
}

func addToolchainBuild(index toolchainIndex, entry toolchainIndexEntry) (toolchainIndex, error) {
	if index.FormatVersion != 1 {
		return index, fmt.Errorf("unsupported index formatVersion %d", index.FormatVersion)
	}
	builds := append(append([]toolchainIndexEntry{}, index.Builds...), entry)
	unique := map[string]toolchainIndexEntry{}
	for _, build := range builds {
		if err := build.validate(); err != nil {
			return index, err
		}
		if prior, ok := unique[build.Commit]; ok && !reflect.DeepEqual(prior, build) {
			return index, fmt.Errorf("conflicting metadata for commit %s", build.Commit)
		}
		unique[build.Commit] = build
	}
	index.Builds = make([]toolchainIndexEntry, 0, len(unique))
	for _, build := range unique {
		index.Builds = append(index.Builds, build)
	}
	sort.Slice(index.Builds, func(i, j int) bool {
		a, b := index.Builds[i], index.Builds[j]
		if a.CommitTime != b.CommitTime {
			return a.CommitTime > b.CommitTime
		}
		return a.Commit > b.Commit
	})
	return index, nil
}

func manifestIndexEntry(data []byte, manifestURL string) (toolchainIndexEntry, error) {
	var m toolchainManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return toolchainIndexEntry{}, err
	}
	if m.FormatVersion != 2 || len(m.Targets) == 0 || len(m.Targets) != len(m.Assets) {
		return toolchainIndexEntry{}, fmt.Errorf("expected manifest v2 with one binary archive per target")
	}
	if err := m.toolchainIdentity.validate(); err != nil {
		return toolchainIndexEntry{}, err
	}
	digest := sha256.Sum256(data)
	entry := toolchainIndexEntry{toolchainIdentity: m.toolchainIdentity, Tag: m.Tag, ManifestURL: manifestURL, ManifestSHA256: hex.EncodeToString(digest[:])}
	assets := map[string]toolchainAsset{}
	for _, asset := range m.Assets {
		if _, duplicate := assets[asset.Name]; duplicate || !digestPattern.MatchString(asset.SHA256) || asset.Size <= 0 || asset.Size > maxToolchainBytes || asset.UnpackedSize <= 0 || asset.UnpackedSize > maxToolchainBytes {
			return entry, fmt.Errorf("invalid manifest asset %q", asset.Name)
		}
		assets[asset.Name] = asset
	}
	for _, target := range m.Targets {
		parts := strings.Split(target, "/")
		if len(parts) != 2 {
			return entry, fmt.Errorf("invalid target %q", target)
		}
		t := Target{parts[0], parts[1]}
		if _, ok := assets[m.toolchainIdentity.asset(t)]; !ok {
			return entry, fmt.Errorf("missing archive for %s", target)
		}
		entry.Platforms = append(entry.Platforms, t.AssetSuffix())
	}
	sort.Strings(entry.Platforms)
	return entry, entry.validate()
}

func runToolchainIndex(args []string) error {
	fs := newFlagSet("toolchain-index")
	manifest := fs.String("manifest", "", "manifest v2 path")
	manifestURL := fs.String("manifest-url", "", "future HTTPS location of this manifest")
	previous := fs.String("previous", "", "optional previous index path")
	out := fs.String("out", "", "index output path")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *manifest == "" || *out == "" || fs.NArg() != 0 {
		return fmt.Errorf("toolchain-index requires --manifest, --manifest-url and --out")
	}
	data, err := readMetadata(*manifest)
	if err != nil {
		return err
	}
	entry, err := manifestIndexEntry(data, *manifestURL)
	if err != nil {
		return err
	}
	index := toolchainIndex{FormatVersion: 1}
	if *previous != "" {
		data, err := readMetadata(*previous)
		if err != nil {
			return err
		}
		index = toolchainIndex{}
		if err := json.Unmarshal(data, &index); err != nil {
			return err
		}
	}
	index, err = addToolchainBuild(index, entry)
	if err != nil {
		return err
	}
	return writeJSONAtomic(*out, index)
}
