package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

var legacyIndexCommitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var legacyIndexDigestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type toolchainIndexEntry struct {
	toolchainIdentity
	Tag            string           `json:"tag,omitempty"`
	ManifestURL    string           `json:"manifestUrl,omitempty"`
	ManifestSHA256 string           `json:"manifestSha256,omitempty"`
	Platforms      []string         `json:"platforms,omitempty"`
	Source         *toolchainSource `json:"source,omitempty"`
}

type toolchainSource struct {
	Repository string `json:"repository"`
}

const toolchainRepository = "https://github.com/kigumi-dev/kigumi.git"

type toolchainIndex struct {
	FormatVersion int                   `json:"formatVersion"`
	Builds        []toolchainIndexEntry `json:"builds"`
}

type legacyToolchainIndex struct {
	FormatVersion int                         `json:"formatVersion"`
	Builds        []legacyToolchainIndexEntry `json:"builds"`
}

type legacyToolchainIndexEntry struct {
	Commit         string           `json:"commit"`
	CommitTime     string           `json:"commitTime"`
	Compat         string           `json:"compat"`
	Tag            string           `json:"tag,omitempty"`
	ManifestURL    string           `json:"manifestUrl,omitempty"`
	ManifestSHA256 string           `json:"manifestSha256,omitempty"`
	Platforms      []string         `json:"platforms,omitempty"`
	Source         *toolchainSource `json:"source,omitempty"`
}

func (legacy legacyToolchainIndexEntry) migrate(formatVersion int) (toolchainIndexEntry, error) {
	if formatVersion == 1 && legacy.Source != nil {
		return toolchainIndexEntry{}, fmt.Errorf("source entries require index formatVersion 2")
	}
	if !legacyIndexCommitPattern.MatchString(legacy.Commit) {
		return toolchainIndexEntry{}, fmt.Errorf("legacy index commit must be a full 40-digit lowercase SHA-1 hex object id")
	}
	commit, err := CommitFromHex(legacy.Commit)
	if err != nil {
		return toolchainIndexEntry{}, err
	}
	entry := toolchainIndexEntry{
		toolchainIdentity: toolchainIdentity{Commit: commit, CommitTime: legacy.CommitTime, Compat: legacy.Compat},
		Tag:               legacy.Tag,
		ManifestURL:       legacy.ManifestURL,
		ManifestSHA256:    legacy.ManifestSHA256,
		Platforms:         legacy.Platforms,
		Source:            legacy.Source,
	}
	if legacy.Source == nil {
		if !legacyIndexDigestPattern.MatchString(legacy.ManifestSHA256) {
			return toolchainIndexEntry{}, fmt.Errorf("legacy index entry requires a 64-digit lowercase SHA256 hex digest")
		}
		digest, err := sha256SRIFromHex(legacy.ManifestSHA256)
		if err != nil {
			return toolchainIndexEntry{}, err
		}
		entry.ManifestSHA256 = digest
	}
	if err := entry.validate(); err != nil {
		return toolchainIndexEntry{}, err
	}
	return entry, nil
}

func (entry toolchainIndexEntry) validate() error {
	if err := entry.toolchainIdentity.validate(); err != nil {
		return err
	}
	if entry.Source != nil {
		if entry.Source.Repository != toolchainRepository {
			return fmt.Errorf("source repository must be %s", toolchainRepository)
		}
		if entry.Tag != "" || entry.ManifestURL != "" || entry.ManifestSHA256 != "" || len(entry.Platforms) != 0 {
			return fmt.Errorf("source entry must not contain binary metadata or a tag")
		}
		return nil
	}
	if err := checkHTTPSURL(entry.ManifestURL); err != nil {
		return fmt.Errorf("manifestUrl: %w", err)
	}
	if !ValidSHA256(entry.ManifestSHA256) || len(entry.Platforms) == 0 {
		return fmt.Errorf("index entry requires a manifest SHA256 SRI digest and platforms")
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

func checkHTTPSURL(value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("expected an HTTPS URL without credentials or fragment")
	}
	return nil
}

func addToolchainBuild(index toolchainIndex, entry toolchainIndexEntry) (toolchainIndex, error) {
	if index.FormatVersion != 3 {
		return index, fmt.Errorf("unsupported index formatVersion %d", index.FormatVersion)
	}
	builds := append(append([]toolchainIndexEntry{}, index.Builds...), entry)
	unique := map[string]toolchainIndexEntry{}
	for _, build := range builds {
		if err := build.validate(); err != nil {
			return index, err
		}
		if prior, ok := unique[build.Commit]; ok {
			if prior.toolchainIdentity != build.toolchainIdentity {
				return index, fmt.Errorf("conflicting identity for commit %s", build.Commit)
			}
			if prior.Source == nil && build.Source != nil {
				continue
			}
			if (prior.Source == nil) == (build.Source == nil) && !reflect.DeepEqual(prior, build) {
				return index, fmt.Errorf("conflicting metadata for commit %s", build.Commit)
			}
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
	if m.FormatVersion != 3 || len(m.Targets) == 0 || len(m.Targets) != len(m.Assets) {
		return toolchainIndexEntry{}, fmt.Errorf("expected manifest v3 with one binary archive per target")
	}
	if err := m.toolchainIdentity.validate(); err != nil {
		return toolchainIndexEntry{}, err
	}
	entry := toolchainIndexEntry{toolchainIdentity: m.toolchainIdentity, Tag: m.Tag, ManifestURL: manifestURL, ManifestSHA256: SHA256Digest(data)}
	assets := map[string]toolchainAsset{}
	for _, asset := range m.Assets {
		if _, duplicate := assets[asset.Name]; duplicate || !ValidSHA256(asset.SHA256) || asset.Size <= 0 || asset.Size > maxToolchainBytes || asset.UnpackedSize <= 0 || asset.UnpackedSize > maxToolchainBytes {
			return entry, fmt.Errorf("invalid manifest asset %q", asset.Name)
		}
		if asset.URL != "" {
			if err := checkHTTPSURL(asset.URL); err != nil {
				return entry, fmt.Errorf("asset %s: %w", asset.Name, err)
			}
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
	manifest := fs.String("manifest", "", "manifest v3 path")
	manifestURL := fs.String("manifest-url", "", "future HTTPS location of this manifest")
	previous := fs.String("previous", "", "optional previous index path")
	sourceRoot := fs.String("source-root", "", "optional clean tagged checkout to verify manifest identity")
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
	if *sourceRoot != "" {
		identity, err := sourceIdentity(*sourceRoot)
		if err != nil {
			return err
		}
		version, err := readVersion(*sourceRoot)
		if err != nil {
			return err
		}
		if entry.toolchainIdentity != identity || entry.Tag != version.Tag {
			return fmt.Errorf("manifest identity does not match the tagged source checkout")
		}
	}
	index, err := readToolchainIndex(*previous)
	if err != nil {
		return err
	}
	index, err = addToolchainBuild(index, entry)
	if err != nil {
		return err
	}
	return writeJSONAtomic(*out, index)
}

func readToolchainIndex(previous string) (toolchainIndex, error) {
	if previous == "" {
		return toolchainIndex{FormatVersion: 3}, nil
	}
	data, err := readMetadata(previous)
	if err != nil {
		return toolchainIndex{}, err
	}
	return parseToolchainIndex(data)
}

func parseToolchainIndex(data []byte) (toolchainIndex, error) {
	var header struct {
		FormatVersion int `json:"formatVersion"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return toolchainIndex{}, err
	}
	switch header.FormatVersion {
	case 3:
		var index toolchainIndex
		if err := json.Unmarshal(data, &index); err != nil {
			return toolchainIndex{}, err
		}
		return index, nil
	case 1, 2:
		var legacy legacyToolchainIndex
		if err := json.Unmarshal(data, &legacy); err != nil {
			return toolchainIndex{}, err
		}
		index := toolchainIndex{FormatVersion: 3, Builds: make([]toolchainIndexEntry, 0, len(legacy.Builds))}
		for _, build := range legacy.Builds {
			entry, err := build.migrate(header.FormatVersion)
			if err != nil {
				return toolchainIndex{}, err
			}
			index.Builds = append(index.Builds, entry)
		}
		return index, nil
	default:
		return toolchainIndex{}, fmt.Errorf("unsupported index formatVersion %d", header.FormatVersion)
	}
}
