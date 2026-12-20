package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const testSourceRecipe = `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":["build","-o","${output}","."],"cwd":"${source}"}]}`

func sourceFixture(t *testing.T, recipe string) string {
	t.Helper()
	root := versionRoot(t)
	if recipe != "" {
		writeFile(t, filepath.Join(root, sourceRecipeFile), recipe)
	}
	gitRun(t, root, "init", "-q")
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-q", "-m", "fixture")
	return root
}

func TestSourceIndexCleanCommit(t *testing.T) {
	t.Setenv("GIT_AUTHOR_DATE", testIdentity.CommitTime)
	t.Setenv("GIT_COMMITTER_DATE", testIdentity.CommitTime)
	root := sourceFixture(t, testSourceRecipe)
	entry, err := sourceIndexEntry(root)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := sourceGit(root, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	commitSRI, err := CommitFromHex(commit)
	if err != nil {
		t.Fatal(err)
	}
	if entry.toolchainIdentity != (toolchainIdentity{commitSRI, testIdentity.CommitTime, "0.1"}) || entry.Source.Repository != toolchainRepository {
		t.Fatalf("identity from checkout: %+v", entry)
	}
	out := filepath.Join(t.TempDir(), "index.json")
	args := []string{"--root", root, "--out", out}
	if err := runSourceIndex(args); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var index toolchainIndex
	if err := json.Unmarshal(before, &index); err != nil {
		t.Fatal(err)
	}
	if index.FormatVersion != 3 || len(index.Builds) != 1 || !reflect.DeepEqual(index.Builds[0], entry) {
		t.Fatalf("source index: %s", before)
	}
	if index.Builds[0].Commit != commitSRI {
		t.Fatalf("source commit = %q, want %q", index.Builds[0].Commit, commitSRI)
	}
	for _, key := range []string{"manifestUrl", "manifestSha256", "platforms", `"tag"`} {
		if strings.Contains(string(before), key) {
			t.Fatalf("source entry contains %s", key)
		}
	}
	if err := runSourceIndex(append(args, "--previous", out)); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(out)
	if err != nil || string(after) != string(before) {
		t.Fatalf("non-idempotent source update: %s, %v", after, err)
	}
}

func TestSourceIndexRejectsDirtyCheckout(t *testing.T) {
	for _, mode := range []string{"modified", "staged", "untracked"} {
		t.Run(mode, func(t *testing.T) {
			root := sourceFixture(t, testSourceRecipe)
			switch mode {
			case "modified", "staged":
				writeFile(t, filepath.Join(root, versionFile), "package version")
				if mode == "staged" {
					gitRun(t, root, "add", versionFile)
				}
			case "untracked":
				writeFile(t, filepath.Join(root, "new.txt"), "untracked")
			}
			if _, err := sourceIndexEntry(root); err == nil || !strings.Contains(err.Error(), "clean checkout") {
				t.Fatalf("dirty source accepted: %v", err)
			}
		})
	}
}

func TestSourceRecipeRequired(t *testing.T) {
	for name, recipe := range map[string]string{
		"missing":          "",
		"unknown version":  `{"formatVersion":2,"tools":["go"],"steps":[{"tool":"go","args":[]}]}`,
		"missing version":  `{"tools":["go"],"steps":[{"tool":"go","args":[]}]}`,
		"missing steps":    `{"formatVersion":1,"tools":["go"]}`,
		"unlisted tool":    `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"make","args":[]}]}`,
		"missing args":     `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go"}]}`,
		"wrong args type":  `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":"build"}]}`,
		"duplicate tools":  `{"formatVersion":1,"tools":["go","go"],"steps":[{"tool":"go","args":[]}]}`,
		"case insensitive": `{"FormatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":[]}]}`,
		"wrong case tools": `{"formatVersion":1,"Tools":["go"],"steps":[{"tool":"go","args":[]}]}`,
		"null arg":         `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":["build",null]}]}`,
		"null cwd":         `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":[],"cwd":null}]}`,
		"null env":         `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":[],"env":null}]}`,
		"null env value":   `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":[],"env":{"X":null}}]}`,
		"invalid tool":     `{"formatVersion":1,"tools":["../go"],"steps":[{"tool":"../go","args":[]}]}`,
		"reserved env":     `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":[],"env":{"GOOS":"linux"}}]}`,
		"invalid env name": `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":[],"env":{"1X":"v"}}]}`,
		"unknown variable": `{"formatVersion":1,"tools":["go"],"steps":[{"tool":"go","args":["${bogus}"]}]}`,
		"oversized":        strings.Repeat(" ", maxSourceRecipeBytes) + testSourceRecipe,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := sourceIndexEntry(sourceFixture(t, recipe)); err == nil {
				t.Fatal("accepted unusable source recipe")
			}
		})
	}
}

func TestSourceRecipeMustBeTracked(t *testing.T) {
	root := sourceFixture(t, "")
	writeFile(t, filepath.Join(root, ".gitignore"), sourceRecipeFile+"\n")
	gitRun(t, root, "add", ".gitignore")
	gitRun(t, root, "commit", "-q", "-m", "ignore local recipe")
	writeFile(t, filepath.Join(root, sourceRecipeFile), testSourceRecipe)
	if _, err := sourceIndexEntry(root); err == nil || !strings.Contains(err.Error(), "tracked") {
		t.Fatalf("accepted recipe outside the commit: %v", err)
	}
}

func TestSourceIndexFailurePreservesOutput(t *testing.T) {
	root := sourceFixture(t, testSourceRecipe)
	for _, previous := range []string{
		`{"builds":[]}`,
		`{"formatVersion":0,"builds":[]}`,
		`{"formatVersion":4,"builds":[]}`,
		`{"formatVersion":1,"builds":[{"commit":"` + testCommit + `","commitTime":"` + testIdentity.CommitTime + `","compat":"0.1","source":{"repository":"` + toolchainRepository + `"}}]}`,
		`{"formatVersion":2,"builds":[{"commit":"` + testCommit + `","commitTime":"` + testIdentity.CommitTime + `","compat":"0.1","tag":"v0.1.0","manifestUrl":"https://example.com/manifest.json","manifestSha256":"not-hex","platforms":["linux_amd64"]}]}`,
		`invalid`,
	} {
		dir := t.TempDir()
		out := filepath.Join(dir, "index.json")
		writeFile(t, out, previous)
		if err := runSourceIndex([]string{"--root", root, "--previous", out, "--out", out}); err == nil {
			t.Fatal("accepted invalid previous index")
		}
		data, err := os.ReadFile(out)
		if err != nil || string(data) != previous {
			t.Fatalf("overwrote previous index: %s, %v", data, err)
		}
	}
}

func TestSourceIndexMigratesLegacyIndex(t *testing.T) {
	t.Setenv("GIT_AUTHOR_DATE", testIdentity.CommitTime)
	t.Setenv("GIT_COMMITTER_DATE", testIdentity.CommitTime)
	root := sourceFixture(t, testSourceRecipe)
	dir := t.TempDir()
	previous := filepath.Join(dir, "previous.json")
	digestHex := strings.Repeat("ab", 32)
	writeFile(t, previous, `{"formatVersion":2,"builds":[{"commit":"`+testCommit+`","commitTime":"`+testIdentity.CommitTime+`","compat":"0.1","tag":"`+testTag+`","manifestUrl":"https://example.com/manifest.json","manifestSha256":"`+digestHex+`","platforms":["linux_amd64"]}]}`)
	out := filepath.Join(dir, "index.json")
	if err := runSourceIndex([]string{"--root", root, "--previous", previous, "--out", out}); err != nil {
		t.Fatal(err)
	}
	index, err := readToolchainIndex(out)
	if err != nil || index.FormatVersion != 3 || len(index.Builds) != 2 {
		t.Fatalf("migrated source index: %+v, %v", index, err)
	}
	var migrated *toolchainIndexEntry
	for i := range index.Builds {
		if index.Builds[i].ManifestURL == "https://example.com/manifest.json" {
			migrated = &index.Builds[i]
		}
	}
	if migrated == nil || migrated.Commit != testCommitSRI || migrated.ManifestSHA256 != mustSHA256SRI(digestHex) {
		t.Fatalf("migrated binary entry: %+v", migrated)
	}
}
