package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const toolchainManifestName = "toolchain-manifest.json"

func releaseAssetNames(dir, version, commit, compat string, targets []Target) ([]string, error) {
	names, err := expectedAssets(version, targets)
	if err != nil {
		return nil, err
	}
	file := filepath.Join(dir, toolchainManifestName)
	if _, err := os.Stat(file); os.IsNotExist(err) {
		return names, nil
	} else if err != nil {
		return nil, err
	}
	data, err := readMetadata(file)
	if err != nil {
		return nil, err
	}
	if _, err := manifestIndexEntry(data, "https://github.com/kigumi-dev/kigumi/releases/download/v"+version+"/"+toolchainManifestName); err != nil {
		return nil, err
	}
	var m toolchainManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Commit != commit || m.Compat != compat || m.Tag != "v"+version || strings.Join(m.Targets, ",") != strings.Join(targetNames(targets), ",") {
		return nil, fmt.Errorf("toolchain manifest does not match the release identity and targets")
	}
	assets := map[string]toolchainAsset{}
	for _, asset := range m.Assets {
		assets[asset.Name] = asset
	}
	for _, target := range targets {
		asset := assets[m.asset(target)]
		archive := filepath.Join(dir, fmt.Sprintf("kigumi_%s_%s.tar.gz", version, target.AssetSuffix()))
		sum, size, err := hashFile(archive)
		if err != nil {
			return nil, err
		}
		unpacked, err := toolchainBinarySize(archive, target.BinaryName())
		if err != nil {
			return nil, err
		}
		if asset.URL == "" || asset.SHA256 != sum || asset.Size != size || asset.UnpackedSize != unpacked {
			return nil, fmt.Errorf("toolchain manifest archive does not match %s", filepath.Base(archive))
		}
	}
	names = append(names, toolchainManifestName)
	sort.Strings(names)
	return names, nil
}
