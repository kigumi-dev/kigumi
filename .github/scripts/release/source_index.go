package main

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func sourceGit(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(data)), nil
}

func sourceIdentity(root string) (toolchainIdentity, error) {
	var entry toolchainIdentity
	root, err := sourceGit(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return entry, err
	}
	status, err := sourceGit(root, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return entry, err
	}
	if status != "" {
		return entry, fmt.Errorf("toolchain metadata requires a clean checkout")
	}
	commitHex, err := sourceGit(root, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return entry, err
	}
	commit, err := canonicalCommitSRI(commitHex)
	if err != nil {
		return entry, err
	}
	stamp, err := sourceGit(root, "show", "-s", "--format=%ct", "HEAD")
	if err != nil {
		return entry, err
	}
	epoch, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return entry, fmt.Errorf("source commit time: %w", err)
	}
	version, err := readVersion(root)
	if err != nil {
		return entry, err
	}
	entry = toolchainIdentity{commit, time.Unix(epoch, 0).UTC().Format(time.RFC3339), version.Toolchain}
	return entry, entry.validate()
}

func sourceIndexEntry(root string) (toolchainIndexEntry, error) {
	root, err := sourceGit(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return toolchainIndexEntry{}, err
	}
	identity, err := sourceIdentity(root)
	if err != nil {
		return toolchainIndexEntry{}, err
	}
	if err := checkSourceRecipe(root); err != nil {
		return toolchainIndexEntry{}, err
	}
	entry := toolchainIndexEntry{toolchainIdentity: identity, Source: &toolchainSource{Repository: toolchainRepository}}
	return entry, entry.validate()
}

func runSourceIndex(args []string) error {
	fs := newFlagSet("source-index")
	root := fs.String("root", ".", "clean source checkout")
	previous := fs.String("previous", "", "optional previous index path")
	out := fs.String("out", "", "index output path outside the source checkout")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *out == "" || fs.NArg() != 0 {
		return fmt.Errorf("source-index requires --out and no positional arguments")
	}
	entry, err := sourceIndexEntry(*root)
	if err != nil {
		return err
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
