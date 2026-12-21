package manager

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/sri"
)

var manifestTargetPartPattern = regexp.MustCompile(`^[a-z0-9]+$`)

func validateManifestTarget(target string) (string, string, error) {
	goos, goarch, ok := strings.Cut(target, "/")
	if !ok || strings.Contains(goarch, "/") || !manifestTargetPartPattern.MatchString(goos) || !manifestTargetPartPattern.MatchString(goarch) {
		return "", "", fmt.Errorf("invalid kigumi manifest target %q", target)
	}
	return goos, goarch, nil
}

func manifestAssetName(commit, commitTime, goos, goarch string) (string, error) {
	date, err := time.Parse(time.RFC3339, commitTime)
	if err != nil || date.UTC().Format(time.RFC3339) != commitTime {
		return "", fmt.Errorf("manifest commitTime %q is not UTC RFC3339", commitTime)
	}
	hex, err := sri.CommitHex(commit)
	if err != nil {
		return "", err
	}
	if len(hex) < 12 {
		return "", fmt.Errorf("commit %q is too short for a manifest asset name", commit)
	}
	return fmt.Sprintf("kigumi_%s-%s_%s_%s.tar.gz", date.UTC().Format("20060102"), hex[:12], goos, goarch), nil
}

type storedArtifact struct {
	FormatVersion  int       `json:"formatVersion"`
	Commit         string    `json:"commit"`
	CommitTime     string    `json:"commitTime"`
	Compat         string    `json:"compat"`
	Tag            string    `json:"tag,omitempty"`
	SourceRepo     string    `json:"sourceRepository,omitempty"`
	ManifestURL    string    `json:"manifestUrl,omitempty"`
	ManifestSHA256 string    `json:"manifestSha256,omitempty"`
	ArchiveURL     string    `json:"archiveUrl,omitempty"`
	ArchiveSHA256  string    `json:"archiveSha256"`
	Binary         string    `json:"binary"`
	BinarySHA256   string    `json:"binarySha256"`
	TreeSHA256     string    `json:"treeSha256"`
	InstalledAt    time.Time `json:"installedAt"`
}

func artifactDir(root, commit string) (string, error) {
	hex, err := sri.CommitHex(commit)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, hex), nil
}

func readStored(root, commit string) (string, storedArtifact, bool) {
	dir, err := artifactDir(root, commit)
	if err != nil {
		return "", storedArtifact{}, false
	}
	data, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
	if err != nil {
		return "", storedArtifact{}, false
	}
	var m storedArtifact
	if err := json.Unmarshal(data, &m); err != nil || m.FormatVersion != 1 || m.Commit != commit {
		return "", storedArtifact{}, false
	}
	bin := filepath.Join(dir, filepath.FromSlash(m.Binary))
	st, err := os.Stat(bin)
	if err != nil || st.IsDir() {
		return "", storedArtifact{}, false
	}
	return bin, m, true
}

type installedArtifact struct {
	bin  string
	meta storedArtifact
}

func allInstalled(opts Options) []installedArtifact {
	return readInstalledArtifacts(opts, os.ReadFile)
}

func readInstalledArtifacts(opts Options, read func(string) ([]byte, error)) []installedArtifact {
	root, err := opts.storeRoot()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []installedArtifact
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		data, err := read(filepath.Join(dir, "metadata.json"))
		if err != nil {
			continue
		}
		var m storedArtifact
		if err := json.Unmarshal(data, &m); err != nil || m.FormatVersion != 1 {
			continue
		}
		wantDir, err := artifactDir(root, m.Commit)
		if err != nil || filepath.Clean(wantDir) != filepath.Clean(dir) {
			continue
		}
		bin := filepath.Join(dir, filepath.FromSlash(m.Binary))
		st, err := os.Stat(bin)
		if err != nil || st.IsDir() {
			continue
		}
		out = append(out, installedArtifact{bin: bin, meta: m})
	}
	return out
}

func refFromStored(m storedArtifact) buildRef {
	return buildRef{Commit: m.Commit, CommitTime: m.CommitTime, Compat: m.Compat, Tag: m.Tag, ManifestURL: m.ManifestURL, ManifestSHA256: m.ManifestSHA256, SourceRepo: m.SourceRepo}
}

func refFromInstalledCommit(commit, constraint string, opts Options) (buildRef, bool, error) {
	root, err := opts.storeRoot()
	if err != nil {
		return buildRef{}, false, err
	}
	_, m, ok := readStored(root, commit)
	if !ok {
		return buildRef{}, false, nil
	}
	ref := refFromStored(m)
	if err := checkRefConstraint(ref, constraint); err != nil {
		return buildRef{}, true, err
	}
	return ref, true, nil
}

func refFromInstalledTag(tag, constraint string, opts Options) (buildRef, bool, error) {
	var found []storedArtifact
	for _, a := range allInstalled(opts) {
		if a.meta.Tag == tag {
			found = append(found, a.meta)
		}
	}
	if len(found) == 0 {
		return buildRef{}, false, nil
	}
	best := found[0]
	for _, m := range found[1:] {
		if m.CommitTime > best.CommitTime || (m.CommitTime == best.CommitTime && m.Commit > best.Commit) {
			best = m
		}
	}
	ref := refFromStored(best)
	if err := checkRefConstraint(ref, constraint); err != nil {
		return buildRef{}, true, err
	}
	return ref, true, nil
}

func refFromInstalledConstraint(constraint string, opts Options) (buildRef, bool, error) {
	var candidates []storedArtifact
	for _, a := range allInstalled(opts) {
		m := a.meta
		ref := refFromStored(m)
		if m.Tag == "" {
			continue
		}
		if checkRefConstraint(ref, constraint) == nil {
			candidates = append(candidates, m)
		}
	}
	if len(candidates) == 0 {
		return buildRef{}, false, nil
	}
	best := candidates[0]
	for _, m := range candidates[1:] {
		if module.CompareVersions(m.Tag, best.Tag) > 0 || (m.Tag == best.Tag && m.CommitTime > best.CommitTime) {
			best = m
		}
	}
	return refFromStored(best), true, nil
}

func newestInstalledRelease(tag string, opts Options) (buildRef, bool, error) {
	var candidates []storedArtifact
	for _, a := range allInstalled(opts) {
		m := a.meta
		if m.Tag == "" || (tag != "" && m.Tag != tag) {
			continue
		}
		candidates = append(candidates, m)
	}
	if len(candidates) == 0 {
		return buildRef{}, false, nil
	}
	best := candidates[0]
	for _, m := range candidates[1:] {
		if module.CompareVersions(m.Tag, best.Tag) > 0 || (m.Tag == best.Tag && m.CommitTime > best.CommitTime) {
			best = m
		}
	}
	return refFromStored(best), true, nil
}

func newestInstalledAny(opts Options) (buildRef, bool, error) {
	all := allInstalled(opts)
	if len(all) == 0 {
		return buildRef{}, false, nil
	}
	best := all[0].meta
	for _, a := range all[1:] {
		m := a.meta
		if m.CommitTime > best.CommitTime || (m.CommitTime == best.CommitTime && m.Commit > best.Commit) {
			best = m
		}
	}
	return refFromStored(best), true, nil
}

func ensureBuild(ref buildRef, offline bool, opts Options) (string, error) {
	root, err := opts.storeRoot()
	if err != nil {
		return "", err
	}
	if bin, _, ok := readStored(root, ref.Commit); ok {
		return bin, nil
	}
	if offline {
		return "", fmt.Errorf("kigumi %s is not installed and --offline forbids fetching it", ref.Commit)
	}
	if ref.ManifestURL == "" {
		if ref.SourceRepo == "" {
			return "", fmt.Errorf("kigumi %s has no manifest URL or source repository", ref.Commit)
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			return "", fmt.Errorf("create toolchain store: %w", err)
		}
		if err := buildFromSource(opts, root, ref); err != nil {
			return "", err
		}
		bin, _, ok := readStored(root, ref.Commit)
		if !ok {
			return "", fmt.Errorf("kigumi %s was built from source but its binary is missing", ref.Commit)
		}
		return bin, nil
	}
	manifestData, err := fetchBytes(ref.ManifestURL, maxManifestBytes)
	if err != nil {
		return "", fmt.Errorf("fetch kigumi manifest: %w", err)
	}
	if got := sri.SHA256Digest(manifestData); got != ref.ManifestSHA256 {
		return "", fmt.Errorf("kigumi manifest digest mismatch: got %s, want %s", got, ref.ManifestSHA256)
	}
	var manifest toolchainManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return "", fmt.Errorf("parse kigumi manifest: %w", err)
	}
	if err := validateManifest(manifest, ref); err != nil {
		return "", err
	}
	asset, rawURL, err := manifestAssetForHost(manifest, ref.ManifestURL)
	if err != nil {
		return "", err
	}
	if err := installArtifact(opts, root, ref, manifest, asset, rawURL); err != nil {
		return "", err
	}
	bin, _, ok := readStored(root, ref.Commit)
	if !ok {
		return "", fmt.Errorf("kigumi %s was installed but its binary is missing", ref.Commit)
	}
	return bin, nil
}

func validateManifest(m toolchainManifest, ref buildRef) error {
	if m.FormatVersion != manifestFormatVersion {
		return fmt.Errorf("unsupported kigumi manifest format %d", m.FormatVersion)
	}
	if m.Commit != ref.Commit || m.CommitTime != ref.CommitTime || m.Compat != ref.Compat {
		return fmt.Errorf("kigumi manifest identity does not match the index entry")
	}
	if ref.Tag != "" && m.Tag != "" && m.Tag != ref.Tag {
		return fmt.Errorf("kigumi manifest tag %q does not match index tag %q", m.Tag, ref.Tag)
	}
	if !sri.ValidCommit(m.Commit) {
		return fmt.Errorf("kigumi manifest commit %q is not an SRI commit id", m.Commit)
	}
	if !compatPattern.MatchString(m.Compat) {
		return fmt.Errorf("kigumi manifest compat %q is not major.minor", m.Compat)
	}
	if len(m.Targets) == 0 || len(m.Assets) == 0 {
		return fmt.Errorf("kigumi manifest has no targets or assets")
	}
	if len(m.Targets) != len(m.Assets) {
		return fmt.Errorf("kigumi manifest must carry one archive per target (%d targets, %d assets)", len(m.Targets), len(m.Assets))
	}
	seenTargets := make(map[string]bool, len(m.Targets))
	expectedAssets := make(map[string]bool, len(m.Targets))
	for _, target := range m.Targets {
		goos, goarch, err := validateManifestTarget(target)
		if err != nil {
			return err
		}
		if seenTargets[target] {
			return fmt.Errorf("duplicate kigumi manifest target %q", target)
		}
		seenTargets[target] = true
		name, err := manifestAssetName(m.Commit, m.CommitTime, goos, goarch)
		if err != nil {
			return fmt.Errorf("kigumi manifest target %s: %w", target, err)
		}
		expectedAssets[name] = true
	}
	seenAssets := make(map[string]bool, len(m.Assets))
	for _, asset := range m.Assets {
		if asset.Name == "" || strings.ContainsRune(asset.Name, 0) || strings.ContainsAny(asset.Name, `/\:`) {
			return fmt.Errorf("invalid kigumi manifest asset name %q", asset.Name)
		}
		if seenAssets[asset.Name] {
			return fmt.Errorf("duplicate kigumi manifest asset %q", asset.Name)
		}
		seenAssets[asset.Name] = true
		if !expectedAssets[asset.Name] {
			return fmt.Errorf("kigumi manifest asset %q does not match any target", asset.Name)
		}
		if asset.Size <= 0 || asset.Size > maxArchiveBytes || asset.UnpackedSize <= 0 || asset.UnpackedSize > maxArchiveBytes {
			return fmt.Errorf("kigumi asset %s has invalid size bounds", asset.Name)
		}
		if !sri.ValidSHA256(asset.SHA256) {
			return fmt.Errorf("kigumi asset %s has invalid sha256", asset.Name)
		}
		if asset.URL != "" {
			if err := validateURL(asset.URL); err != nil {
				return fmt.Errorf("kigumi asset %s has invalid url: %w", asset.Name, err)
			}
		}
	}
	return nil
}

func manifestAssetForHost(m toolchainManifest, manifestURL string) (toolchainAsset, string, error) {
	target := runtime.GOOS + "/" + runtime.GOARCH
	found := false
	for _, t := range m.Targets {
		if t == target {
			found = true
			break
		}
	}
	if !found {
		return toolchainAsset{}, "", fmt.Errorf("kigumi release has no %s target", target)
	}
	name, err := manifestAssetName(m.Commit, m.CommitTime, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return toolchainAsset{}, "", err
	}
	var matched []toolchainAsset
	for _, a := range m.Assets {
		if a.Name == name {
			matched = append(matched, a)
		}
	}
	if len(matched) != 1 {
		return toolchainAsset{}, "", fmt.Errorf("kigumi release has %d archives for %s, want 1", len(matched), target)
	}
	a := matched[0]
	if a.Size <= 0 || a.Size > maxArchiveBytes || a.UnpackedSize <= 0 || a.UnpackedSize > maxArchiveBytes {
		return toolchainAsset{}, "", fmt.Errorf("kigumi asset %s has invalid size bounds", a.Name)
	}
	if !sri.ValidSHA256(a.SHA256) {
		return toolchainAsset{}, "", fmt.Errorf("kigumi asset %s has invalid sha256", a.Name)
	}
	raw := a.URL
	if raw == "" {
		base, err := url.Parse(manifestURL)
		if err != nil {
			return toolchainAsset{}, "", err
		}
		rel, err := url.Parse(a.Name)
		if err != nil {
			return toolchainAsset{}, "", err
		}
		raw = base.ResolveReference(rel).String()
	}
	if err := validateURL(raw); err != nil {
		return toolchainAsset{}, "", err
	}
	return a, raw, nil
}

func installArtifact(opts Options, root string, ref buildRef, manifest toolchainManifest, asset toolchainAsset, rawURL string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create toolchain store: %w", err)
	}
	stage, err := os.MkdirTemp(root, ".staging-")
	if err != nil {
		return fmt.Errorf("create toolchain staging directory: %w", err)
	}
	defer os.RemoveAll(stage)
	archive := filepath.Join(stage, "archive.tar.gz")
	size, sum, err := downloadToFile(rawURL, archive, maxArchiveBytes)
	if err != nil {
		return fmt.Errorf("download kigumi %s: %w", ref.Commit, err)
	}
	if size != asset.Size {
		return fmt.Errorf("kigumi archive size mismatch: got %d, want %d", size, asset.Size)
	}
	if sum != asset.SHA256 {
		return fmt.Errorf("kigumi archive digest mismatch: got %s, want %s", sum, asset.SHA256)
	}
	extractDir := filepath.Join(stage, "extract")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return err
	}
	maxExtract := asset.UnpackedSize*2 + (16 << 20)
	if err := extractTarGz(archive, extractDir, maxExtract); err != nil {
		return fmt.Errorf("extract kigumi archive: %w", err)
	}
	bin, err := findBinary(extractDir)
	if err != nil {
		return err
	}
	if err := os.Chmod(bin, 0o755); err != nil && runtime.GOOS != "windows" {
		return err
	}
	if err := verifyBinaryIdentity(opts, bin, manifest); err != nil {
		return err
	}
	tree, err := module.TreeHash(extractDir)
	if err != nil {
		return fmt.Errorf("hash kigumi tree: %w", err)
	}
	binData, err := os.ReadFile(bin)
	if err != nil {
		return err
	}
	binDigest := sri.SHA256Digest(binData)
	rel, err := filepath.Rel(extractDir, bin)
	if err != nil {
		return err
	}
	meta := storedArtifact{
		FormatVersion:  1,
		Commit:         manifest.Commit,
		CommitTime:     manifest.CommitTime,
		Compat:         manifest.Compat,
		Tag:            manifest.Tag,
		ManifestURL:    ref.ManifestURL,
		ManifestSHA256: ref.ManifestSHA256,
		ArchiveURL:     rawURL,
		ArchiveSHA256:  asset.SHA256,
		Binary:         filepath.ToSlash(rel),
		BinarySHA256:   binDigest,
		TreeSHA256:     tree,
		InstalledAt:    time.Now().UTC(),
	}
	if meta.Tag == "" {
		meta.Tag = ref.Tag
	}
	metaData, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(extractDir, "metadata.json"), metaData, 0o644); err != nil {
		return err
	}
	finalDir, err := artifactDir(root, ref.Commit)
	if err != nil {
		return err
	}
	if _, err := os.Stat(finalDir); err == nil {
		return nil
	}
	if err := os.Rename(extractDir, finalDir); err != nil {
		if _, statErr := os.Stat(finalDir); statErr == nil {
			return nil
		}
		return fmt.Errorf("commit kigumi artifact: %w", err)
	}
	return nil
}

func downloadToFile(raw, path string, limit int64) (int64, string, error) {
	if err := validateURL(raw); err != nil {
		return 0, "", err
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(raw)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("GET %s: HTTP %s", raw, resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, limit+1))
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(path)
		return 0, "", copyErr
	}
	if closeErr != nil {
		return 0, "", closeErr
	}
	if n > limit {
		os.Remove(path)
		return 0, "", fmt.Errorf("download exceeds %d bytes", limit)
	}
	sum, _ := sri.Format(sri.SHA256, h.Sum(nil))
	return n, sum, nil
}

func archiveEntryName(raw string) (string, error) {
	name := strings.TrimSuffix(strings.TrimPrefix(raw, "./"), "/")
	if name == "" || name == "." || name == ".." || strings.ContainsRune(name, 0) || strings.ContainsAny(name, "\\:<>\"|?*") {
		return "", fmt.Errorf("unsafe archive entry %q", raw)
	}
	if path.IsAbs(name) || path.Clean(name) != name || strings.HasPrefix(name, "../") {
		return "", fmt.Errorf("unsafe archive entry %q", raw)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("unsafe archive entry %q", raw)
		}
	}
	for _, segment := range strings.Split(name, "/") {
		if strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") || isWindowsReservedArchiveName(segment) {
			return "", fmt.Errorf("unsafe archive entry %q", raw)
		}
	}
	return name, nil
}

var windowsReservedArchiveNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM0": true, "COM1": true, "COM2": true, "COM3": true, "COM4": true,
	"COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT0": true, "LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true,
	"LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

func isWindowsReservedArchiveName(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	return windowsReservedArchiveNames[strings.ToUpper(base)]
}

func extractTarGz(archive, dest string, maxBytes int64) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	var total int64
	entries := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		entries++
		if entries > 256 {
			return fmt.Errorf("archive has too many entries")
		}
		name, err := archiveEntryName(hdr.Name)
		if err != nil {
			return err
		}
		if seen[name] {
			return fmt.Errorf("archive has duplicate entry %q", hdr.Name)
		}
		seen[name] = true
		target := filepath.Join(dest, filepath.FromSlash(name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if hdr.FileInfo().Mode()&0o111 != 0 || filepath.Base(target) == "kigumi" || filepath.Base(target) == "kigumi.exe" {
				mode = 0o755
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			remaining := maxBytes - total
			if remaining < 0 {
				out.Close()
				return fmt.Errorf("archive expands beyond %d bytes", maxBytes)
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, remaining+1))
			closeErr := out.Close()
			total += n
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			if total > maxBytes {
				return fmt.Errorf("archive expands beyond %d bytes", maxBytes)
			}
		default:
			return fmt.Errorf("archive contains unsupported entry %q", name)
		}
	}
	return nil
}

func findBinary(dir string) (string, error) {
	var found []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Name() == "kigumi" || d.Name() == "kigumi.exe" {
			found = append(found, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(found) != 1 {
		return "", fmt.Errorf("kigumi archive contains %d compiler binaries, want 1", len(found))
	}
	return found[0], nil
}

func verifyBinaryIdentity(opts Options, bin string, manifest toolchainManifest) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "version", "--json")
	cmd.Env = append(append([]string(nil), opts.Env...), "KIGUMI_TOOLCHAIN_REEXEC=1")
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("verify downloaded kigumi binary: %w", err)
	}
	var info versionInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return fmt.Errorf("parse downloaded kigumi version: %w", err)
	}
	if info.Dirty {
		return fmt.Errorf("downloaded kigumi binary reports a dirty build")
	}
	if info.Commit != manifest.Commit {
		return fmt.Errorf("downloaded kigumi commit %s does not match manifest %s", info.Commit, manifest.Commit)
	}
	mtime, err := time.Parse(time.RFC3339, manifest.CommitTime)
	if err != nil {
		return fmt.Errorf("manifest commitTime: %w", err)
	}
	itime, err := time.Parse(time.RFC3339, info.CommitTime)
	if err != nil || !mtime.Equal(itime) {
		return fmt.Errorf("downloaded kigumi commit time %s does not match manifest %s", info.CommitTime, manifest.CommitTime)
	}
	if info.Compat != manifest.Compat {
		return fmt.Errorf("downloaded kigumi compat %s does not match manifest %s", info.Compat, manifest.Compat)
	}
	if manifest.Tag != "" {
		tag, err := module.ParseVersionTag(manifest.Tag)
		if err != nil {
			return fmt.Errorf("manifest tag: %w", err)
		}
		want := strings.TrimPrefix(tag.Version.String(), "v")
		if info.Release != want {
			return fmt.Errorf("downloaded kigumi release %s does not match tag %s", info.Release, manifest.Tag)
		}
	}
	return nil
}
