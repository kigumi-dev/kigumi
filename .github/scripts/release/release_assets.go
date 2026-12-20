package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const toolchainManifestName = "toolchain-manifest.json"

func releaseAssetNames(dir, version, commit, compat, commitTime, releaseBase string, targets []Target) ([]string, error) {
	names, err := expectedAssets(version, targets)
	if err != nil {
		return nil, err
	}
	commit, err = canonicalCommitSRI(commit)
	if err != nil {
		return nil, err
	}
	file := filepath.Join(dir, toolchainManifestName)
	if _, err := os.Stat(file); os.IsNotExist(err) {
		return names, nil
	} else if err != nil {
		return nil, err
	}
	if commitTime == "" || releaseBase == "" {
		return nil, fmt.Errorf("toolchain manifest verification requires --commit-time and --release-base-url")
	}
	if err := checkHTTPSURL(releaseBase); err != nil {
		return nil, fmt.Errorf("release-base-url: %w", err)
	}
	if parsed, _ := url.Parse(releaseBase); parsed.RawQuery != "" {
		return nil, fmt.Errorf("release-base-url must not contain a query")
	}
	data, err := readMetadata(file)
	if err != nil {
		return nil, err
	}
	var m toolchainManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if err := m.toolchainIdentity.validate(); err != nil {
		return nil, err
	}
	if m.Commit != commit || m.Compat != compat || m.CommitTime != commitTime || m.Tag != "v"+version || strings.Join(m.Targets, ",") != strings.Join(targetNames(targets), ",") {
		return nil, fmt.Errorf("toolchain manifest does not match the release identity, commit time, and targets")
	}
	if _, err := manifestIndexEntry(data, "https://github.com/kigumi-dev/kigumi/releases/download/v"+version+"/"+toolchainManifestName); err != nil {
		return nil, err
	}
	assets := map[string]toolchainAsset{}
	for _, asset := range m.Assets {
		if _, dup := assets[asset.Name]; dup {
			return nil, fmt.Errorf("toolchain manifest has duplicate asset %s", asset.Name)
		}
		assets[asset.Name] = asset
	}
	for _, target := range targets {
		asset := assets[m.asset(target)]
		archiveName := fmt.Sprintf("kigumi_%s_%s.tar.gz", version, target.AssetSuffix())
		archive := filepath.Join(dir, archiveName)
		sum, size, err := hashFile(archive)
		if err != nil {
			return nil, err
		}
		digest, err := sha256SRIFromHex(sum)
		if err != nil {
			return nil, err
		}
		unpacked, err := toolchainBinarySize(archive, target.BinaryName())
		if err != nil {
			return nil, err
		}
		expectedURL, err := url.JoinPath(releaseBase, archiveName)
		if err != nil {
			return nil, err
		}
		if asset.URL != expectedURL || asset.SHA256 != digest || asset.Size != size || asset.UnpackedSize != unpacked {
			return nil, fmt.Errorf("toolchain manifest archive does not match %s", filepath.Base(archive))
		}
	}
	names = append(names, toolchainManifestName)
	sort.Strings(names)
	return names, nil
}
