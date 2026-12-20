// Package manager performs Go-style automatic Kigumi compiler selection:
// a local compiler is used when it satisfies the project Toolchain record;
// otherwise a verified release build is installed and re-executed.
package manager

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"kigumi/internal/toolchain/module"
	"kigumi/internal/toolchain/sri"
	"kigumi/internal/toolchain/version"
)

const (
	indexFormatVersion    = 3
	manifestFormatVersion = 3
	defaultIndexURL       = "https://github.com/kigumi-dev/kigumi/releases/download/index/index.json"
	maxIndexBytes         = 1 << 20
	maxManifestBytes      = 1 << 20
	maxArchiveBytes       = 512 << 20
)

var compatPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)

type indexFile struct {
	FormatVersion int          `json:"formatVersion"`
	Builds        []indexBuild `json:"builds"`
}

type indexBuild struct {
	Commit         string       `json:"commit"`
	CommitTime     string       `json:"commitTime"`
	Compat         string       `json:"compat"`
	Tag            string       `json:"tag,omitempty"`
	ManifestURL    string       `json:"manifestUrl,omitempty"`
	ManifestSHA256 string       `json:"manifestSha256,omitempty"`
	Platforms      []string     `json:"platforms,omitempty"`
	Source         *indexSource `json:"source,omitempty"`
}

type indexSource struct {
	Repository string `json:"repository"`
}

type toolchainManifest struct {
	FormatVersion int              `json:"formatVersion"`
	Commit        string           `json:"commit"`
	CommitTime    string           `json:"commitTime"`
	Compat        string           `json:"compat"`
	Tag           string           `json:"tag,omitempty"`
	Targets       []string         `json:"targets"`
	Assets        []toolchainAsset `json:"assets"`
}

type toolchainAsset struct {
	Name         string `json:"name"`
	SHA256       string `json:"sha256"`
	Size         int64  `json:"size"`
	UnpackedSize int64  `json:"unpackedSize"`
	URL          string `json:"url,omitempty"`
}

type versionInfo struct {
	Release    string `json:"release"`
	Commit     string `json:"commit"`
	CommitTime string `json:"commitTime"`
	Dirty      bool   `json:"dirty"`
	Compat     string `json:"compat"`
}

type buildRef struct {
	Commit         string
	CommitTime     string
	Compat         string
	Tag            string
	ManifestURL    string
	ManifestSHA256 string
	SourceRepo     string
}

// MaybeReexec selects and runs the target compiler when the project or
// KIGUMI_TOOLCHAIN requires a different one. It reports whether a child was
// run and its exit code.
func MaybeReexec(args []string, stderr io.Writer) (bool, int, error) {
	if os.Getenv("KIGUMI_TOOLCHAIN_REEXEC") != "" {
		return false, 0, nil
	}
	mode := os.Getenv("KIGUMI_TOOLCHAIN")
	if mode == "" {
		mode = "auto"
	}
	path, hasManifest, err := locateManifest(args)
	if err != nil {
		return false, 0, err
	}
	var tc module.Toolchain
	if hasManifest {
		var ok bool
		tc, ok, err = module.ReadToolchainForSelection(path)
		if err != nil {
			return false, 0, err
		}
		hasManifest = ok
	}
	current := version.Current()
	offline := flagPresent(args, "--offline")

	if mode == "local" {
		if hasManifest && !currentSatisfies(tc, current) {
			return false, 0, fmt.Errorf("KIGUMI_TOOLCHAIN=local but the local compiler %s does not satisfy %s", compilerIdentity(current), path)
		}
		return false, 0, nil
	}
	if mode == "auto" {
		if !hasManifest || currentSatisfies(tc, current) {
			return false, 0, nil
		}
		ref, err := resolveManifest(tc, current, offline)
		if err != nil {
			return false, 0, err
		}
		if currentMatches(ref, current) {
			return false, 0, nil
		}
		bin, err := ensureBuild(ref, offline)
		if err != nil {
			return false, 0, err
		}
		return runChild(bin, args, stderr)
	}
	ref, local, err := resolveExplicit(mode, current, offline)
	if err != nil {
		return false, 0, err
	}
	if local {
		return false, 0, nil
	}
	bin, err := ensureBuild(ref, offline)
	if err != nil {
		return false, 0, err
	}
	return runChild(bin, args, stderr)
}

func compilerIdentity(p version.Provenance) string {
	if p.Commit == "" || p.Commit == "unknown" {
		return p.Release
	}
	return p.Release + " " + p.Commit
}

// locateManifest finds the workspace or module manifest that selects the
// compiler for this invocation.
func locateManifest(args []string) (string, bool, error) {
	base, _ := os.Getwd()
	start := base
	workspace := ""
	for i := 1; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--workspace" && i+1 < len(args):
			workspace = args[i+1]
			i++
		case strings.HasPrefix(a, "--workspace="):
			workspace = strings.TrimPrefix(a, "--workspace=")
		case (a == "-C" || a == "--chdir" || a == "--directory") && i+1 < len(args):
			if filepath.IsAbs(args[i+1]) {
				start = args[i+1]
			} else {
				start = filepath.Join(base, args[i+1])
			}
			i++
		case strings.HasPrefix(a, "--chdir="):
			start = argsValue(base, strings.TrimPrefix(a, "--chdir="))
		case strings.HasPrefix(a, "-C="):
			start = argsValue(base, strings.TrimPrefix(a, "-C="))
		}
	}
	if workspace != "" {
		path := argsValue(start, workspace)
		if _, err := os.Stat(path); err == nil {
			return path, true, nil
		}
		return "", false, nil
	}
	if path, ok := walkManifest(start); ok {
		return path, true, nil
	}
	for i := 1; i < len(args); i++ {
		a := args[i]
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		p := argsValue(start, a)
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if st.IsDir() {
			if path, ok := walkManifest(p); ok {
				return path, true, nil
			}
			continue
		}
		base := filepath.Base(p)
		if base == module.WorkspaceFileName || base == module.ManifestName {
			return p, true, nil
		}
		if strings.HasSuffix(base, ".kg") {
			if root, ok := module.FindModuleRoot(filepath.Dir(p)); ok {
				return filepath.Join(root, module.ManifestName), true, nil
			}
		}
	}
	return "", false, nil
}

func argsValue(base, value string) string {
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Clean(filepath.Join(base, value))
}

func walkManifest(start string) (string, bool) {
	abs, err := filepath.Abs(start)
	if err != nil {
		abs = start
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		ws := filepath.Join(dir, module.WorkspaceFileName)
		if _, err := os.Stat(ws); err == nil {
			return ws, true
		}
		mod := filepath.Join(dir, module.ManifestName)
		if _, err := os.Stat(mod); err == nil {
			return mod, true
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
	}
}

func flagPresent(args []string, name string) bool {
	for _, a := range args {
		if a == name || a == name+"=true" {
			return true
		}
	}
	return false
}

func currentSatisfies(tc module.Toolchain, p version.Provenance) bool {
	if !releaseSatisfies(tc.Kigumi.Version, p.Release) {
		return false
	}
	src := tc.Kigumi.Source
	if src == nil {
		return true
	}
	if src.Commit != "" {
		return !p.Dirty && p.Commit == src.Commit
	}
	if src.Tag != "" {
		return !p.Dirty && p.Tag == src.Tag
	}
	return false
}

func releaseSatisfies(constraint, release string) bool {
	if constraint == "" {
		return true
	}
	rng, err := module.ParseVersionRange(constraint)
	if err != nil {
		return false
	}
	tag, err := module.ParseVersionTag("v" + strings.TrimPrefix(release, "v"))
	if err != nil {
		return false
	}
	return rng.Accepts(tag.Version)
}

func releaseFromTag(tag string) (string, bool) {
	if tag == "" {
		return "", false
	}
	t, err := module.ParseVersionTag(tag)
	if err != nil {
		return "", false
	}
	return strings.TrimPrefix(t.Version.String(), "v"), true
}

func resolveManifest(tc module.Toolchain, current version.Provenance, offline bool) (buildRef, error) {
	src := tc.Kigumi.Source
	constraint := tc.Kigumi.Version
	if src != nil {
		if src.Commit != "" {
			if ref, ok, err := refFromInstalledCommit(src.Commit, constraint); ok || err != nil {
				return ref, err
			}
			if offline {
				return buildRef{}, fmt.Errorf("kigumi %s is not installed and --offline forbids fetching it", src.Commit)
			}
			entry, err := indexByCommit(src.Commit)
			if err != nil {
				return buildRef{}, err
			}
			ref := refFromIndex(entry)
			if err := checkRefConstraint(ref, constraint); err != nil {
				return buildRef{}, err
			}
			return ref, nil
		}
		if src.Tag != "" {
			if ref, ok, err := refFromInstalledTag(src.Tag, constraint); ok || err != nil {
				return ref, err
			}
			if offline {
				return buildRef{}, fmt.Errorf("kigumi tag %s is not installed and --offline forbids fetching it", src.Tag)
			}
			entry, err := indexByTag(src.Tag)
			if err != nil {
				return buildRef{}, err
			}
			ref := refFromIndex(entry)
			if err := checkRefConstraint(ref, constraint); err != nil {
				return buildRef{}, err
			}
			return ref, nil
		}
	}
	if ref, ok, err := refFromInstalledConstraint(constraint); ok || err != nil {
		return ref, err
	}
	if offline {
		return buildRef{}, fmt.Errorf("no installed compiler satisfies %s and --offline forbids fetching one", constraint)
	}
	entry, err := indexForConstraint(constraint)
	if err != nil {
		return buildRef{}, err
	}
	return refFromIndex(entry), nil
}

func resolveExplicit(selector string, current version.Provenance, offline bool) (buildRef, bool, error) {
	sel := strings.TrimSpace(selector)
	sel = strings.TrimPrefix(sel, "kigumi@")
	switch sel {
	case "release", "latest":
		if offline {
			ref, ok, err := newestInstalledRelease("")
			if err != nil {
				return buildRef{}, false, err
			}
			if !ok {
				return buildRef{}, false, fmt.Errorf("no installed release compiler available offline")
			}
			return ref, false, nil
		}
		entry, err := indexNewestRelease("")
		if err != nil {
			return buildRef{}, false, err
		}
		return refFromIndex(entry), false, nil
	case "dev":
		if offline {
			ref, ok, err := newestInstalledAny()
			if err != nil {
				return buildRef{}, false, err
			}
			if !ok {
				return buildRef{}, false, fmt.Errorf("no installed compiler available offline")
			}
			return ref, false, nil
		}
		entry, err := indexNewestAny()
		if err != nil {
			return buildRef{}, false, err
		}
		return refFromIndex(entry), false, nil
	}
	if sri.ValidCommit(sel) {
		if !current.Dirty && current.Commit == sel {
			return buildRef{}, true, nil
		}
		if ref, ok, err := refFromInstalledCommit(sel, ""); ok || err != nil {
			return ref, false, err
		}
		if offline {
			return buildRef{}, false, fmt.Errorf("kigumi %s is not installed and --offline forbids fetching it", sel)
		}
		entry, err := indexByCommit(sel)
		if err != nil {
			return buildRef{}, false, err
		}
		return refFromIndex(entry), false, nil
	}
	tag := sel
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	if !current.Dirty && "v"+current.Release == tag {
		return buildRef{}, true, nil
	}
	if ref, ok, err := refFromInstalledTag(tag, ""); ok || err != nil {
		return ref, false, err
	}
	if offline {
		return buildRef{}, false, fmt.Errorf("kigumi %s is not installed and --offline forbids fetching it", tag)
	}
	entry, err := indexByTag(tag)
	if err != nil {
		return buildRef{}, false, err
	}
	return refFromIndex(entry), false, nil
}

func currentMatches(ref buildRef, p version.Provenance) bool {
	if p.Dirty || p.Commit == "" || p.Commit == "unknown" || p.Commit != ref.Commit {
		return false
	}
	if release, ok := releaseFromTag(ref.Tag); ok && p.Release != release {
		return false
	}
	return true
}

func refFromIndex(e indexBuild) buildRef {
	ref := buildRef{Commit: e.Commit, CommitTime: e.CommitTime, Compat: e.Compat, Tag: e.Tag, ManifestURL: e.ManifestURL, ManifestSHA256: e.ManifestSHA256}
	if e.Source != nil {
		ref.SourceRepo = e.Source.Repository
	}
	return ref
}

func checkRefConstraint(ref buildRef, constraint string) error {
	if constraint == "" {
		return nil
	}
	release, ok := releaseFromTag(ref.Tag)
	if !ok {
		if ref.Compat != "" {
			release = ref.Compat + ".0"
		} else {
			return fmt.Errorf("release has no version tag to check against %s", constraint)
		}
	}
	if !releaseSatisfies(constraint, release) {
		return fmt.Errorf("selected kigumi %s does not satisfy %s", release, constraint)
	}
	return nil
}

func fetchIndex() (indexFile, error) {
	u := os.Getenv("KIGUMI_INDEX_URL")
	if u == "" {
		u = defaultIndexURL
	}
	data, err := fetchBytes(u, maxIndexBytes)
	if err != nil {
		return indexFile{}, fmt.Errorf("fetch kigumi toolchain index: %w", err)
	}
	var idx indexFile
	if err := json.Unmarshal(data, &idx); err != nil {
		return indexFile{}, fmt.Errorf("parse kigumi toolchain index: %w", err)
	}
	if idx.FormatVersion != indexFormatVersion {
		return indexFile{}, fmt.Errorf("unsupported kigumi toolchain index format %d", idx.FormatVersion)
	}
	for i := range idx.Builds {
		if err := validateIndexBuild(idx.Builds[i]); err != nil {
			return indexFile{}, fmt.Errorf("toolchain index build %d: %w", i, err)
		}
	}
	return idx, nil
}

func validateIndexBuild(b indexBuild) error {
	if !sri.ValidCommit(b.Commit) {
		return fmt.Errorf("commit %q is not an SRI commit id", b.Commit)
	}
	t, err := time.Parse(time.RFC3339, b.CommitTime)
	if err != nil || t.UTC().Format(time.RFC3339) != b.CommitTime {
		return fmt.Errorf("commitTime %q is not UTC RFC3339", b.CommitTime)
	}
	if !compatPattern.MatchString(b.Compat) {
		return fmt.Errorf("compat %q is not major.minor", b.Compat)
	}
	if b.Source != nil {
		if err := validateSourceRepo(b.Source.Repository); err != nil {
			return fmt.Errorf("source repository: %w", err)
		}
		if b.Tag != "" || b.ManifestURL != "" || b.ManifestSHA256 != "" || len(b.Platforms) != 0 {
			return fmt.Errorf("source entry must not carry binary metadata, platforms or a tag")
		}
	}
	if b.ManifestURL != "" {
		if err := validateURL(b.ManifestURL); err != nil {
			return fmt.Errorf("manifestUrl: %w", err)
		}
		if !sri.ValidSHA256(b.ManifestSHA256) {
			return fmt.Errorf("manifestSha256 %q is not a sha256 SRI digest", b.ManifestSHA256)
		}
		if len(b.Platforms) == 0 {
			return fmt.Errorf("manifest entry has no platforms")
		}
	}
	if b.ManifestURL == "" && b.Source == nil {
		return fmt.Errorf("build entry has neither a manifest nor a source")
	}
	return nil
}

func indexEntries() ([]indexBuild, error) {
	idx, err := fetchIndex()
	if err != nil {
		return nil, err
	}
	var out []indexBuild
	for _, b := range idx.Builds {
		if b.ManifestURL == "" && b.Source == nil {
			continue
		}
		out = append(out, b)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("kigumi toolchain index has no builds")
	}
	return out, nil
}

func entryUsable(e indexBuild, platform string) bool {
	if e.Source != nil && e.ManifestURL == "" {
		return true
	}
	return entryHasPlatform(e, platform)
}

func entryHasPlatform(e indexBuild, platform string) bool {
	for _, p := range e.Platforms {
		if p == platform {
			return true
		}
	}
	return false
}

func hostPlatform() string { return runtime.GOOS + "_" + runtime.GOARCH }

func indexByCommit(commit string) (indexBuild, error) {
	entries, err := indexEntries()
	if err != nil {
		return indexBuild{}, err
	}
	var sourceFallback *indexBuild
	for i := range entries {
		e := entries[i]
		if e.Commit != commit || !entryUsable(e, hostPlatform()) {
			continue
		}
		if e.ManifestURL != "" {
			return e, nil
		}
		if e.Source != nil && sourceFallback == nil {
			sourceFallback = &entries[i]
		}
	}
	if sourceFallback != nil {
		return *sourceFallback, nil
	}
	return indexBuild{}, fmt.Errorf("kigumi toolchain index has no %s build for %s", commit, hostPlatform())
}

func indexByTag(tag string) (indexBuild, error) {
	entries, err := indexEntries()
	if err != nil {
		return indexBuild{}, err
	}
	var found []indexBuild
	for _, e := range entries {
		if e.Tag == tag && entryHasPlatform(e, hostPlatform()) {
			found = append(found, e)
		}
	}
	if len(found) == 0 {
		return indexBuild{}, fmt.Errorf("kigumi toolchain index has no %s for %s", tag, hostPlatform())
	}
	return newestBuild(found), nil
}

func indexForConstraint(constraint string) (indexBuild, error) {
	entries, err := indexEntries()
	if err != nil {
		return indexBuild{}, err
	}
	var candidates []indexBuild
	for _, e := range entries {
		if e.Tag == "" || !entryHasPlatform(e, hostPlatform()) {
			continue
		}
		release, ok := releaseFromTag(e.Tag)
		if !ok || !releaseSatisfies(constraint, release) {
			continue
		}
		candidates = append(candidates, e)
	}
	if len(candidates) == 0 {
		return indexBuild{}, fmt.Errorf("kigumi toolchain index has no release satisfying %s for %s", constraint, hostPlatform())
	}
	best := candidates[0]
	for _, e := range candidates[1:] {
		if module.CompareVersions(e.Tag, best.Tag) > 0 || (e.Tag == best.Tag && e.CommitTime > best.CommitTime) {
			best = e
		}
	}
	return best, nil
}

func indexNewestRelease(tag string) (indexBuild, error) {
	entries, err := indexEntries()
	if err != nil {
		return indexBuild{}, err
	}
	var candidates []indexBuild
	for _, e := range entries {
		if e.Tag == "" || !entryHasPlatform(e, hostPlatform()) {
			continue
		}
		if tag != "" && e.Tag != tag {
			continue
		}
		candidates = append(candidates, e)
	}
	if len(candidates) == 0 {
		return indexBuild{}, fmt.Errorf("kigumi toolchain index has no release for %s", hostPlatform())
	}
	best := candidates[0]
	for _, e := range candidates[1:] {
		if module.CompareVersions(e.Tag, best.Tag) > 0 || (e.Tag == best.Tag && e.CommitTime > best.CommitTime) {
			best = e
		}
	}
	return best, nil
}

func indexNewestAny() (indexBuild, error) {
	entries, err := indexEntries()
	if err != nil {
		return indexBuild{}, err
	}
	var candidates []indexBuild
	for _, e := range entries {
		if entryHasPlatform(e, hostPlatform()) {
			candidates = append(candidates, e)
		}
	}
	if len(candidates) == 0 {
		return indexBuild{}, fmt.Errorf("kigumi toolchain index has no build for %s", hostPlatform())
	}
	return newestBuild(candidates), nil
}

func newestBuild(entries []indexBuild) indexBuild {
	best := entries[0]
	for _, e := range entries[1:] {
		if e.CommitTime > best.CommitTime || (e.CommitTime == best.CommitTime && e.Commit > best.Commit) {
			best = e
		}
	}
	return best
}

func validateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "https" {
		if u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1") {
			return nil
		}
		return fmt.Errorf("URL %q must use https", raw)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("URL %q has no host", raw)
	}
	return nil
}

func fetchBytes(raw string, limit int64) ([]byte, error) {
	if err := validateURL(raw); err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(raw)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %s", raw, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("GET %s: response exceeds %d bytes", raw, limit)
	}
	return data, nil
}

func runChild(bin string, args []string, stderr io.Writer) (bool, int, error) {
	cmd := exec.Command(bin, args[1:]...)
	if len(args) > 0 {
		cmd.Args[0] = args[0]
	}
	cmd.Env = append(os.Environ(), "KIGUMI_TOOLCHAIN_REEXEC=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = stderr
	cmd.Stdin = os.Stdin
	err := cmd.Run()
	if err == nil {
		return true, 0, nil
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return true, ee.ExitCode(), nil
	}
	return false, 0, err
}
