package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolchainReleasePublisher(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is required by the publisher")
	}
	script, err := filepath.Abs("publish-toolchain-index.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, event, commit, runCommit, tagCommit, release, manifest string
		producerFails, fail                                          bool
	}{
		{name: "tag push", event: "push"},
		{name: "sha256 commit push", event: "push", commit: strings.Repeat("ab", 32)},
		{name: "manual tag differs from dispatch branch", event: "workflow_dispatch", runCommit: strings.Repeat("f", 40)},
		{name: "tag push differs from run", event: "push", runCommit: strings.Repeat("f", 40), fail: true},
		{name: "invalid run commit", event: "workflow_dispatch", runCommit: strings.Repeat("a", 41), fail: true},
		{name: "tag moved", event: "workflow_dispatch", tagCommit: strings.Repeat("f", 40), fail: true},
		{name: "missing manifest", event: "push", release: `{"tag_name":"v0.1.0","draft":false,"assets":[]}`, fail: true},
		{name: "draft release", event: "push", release: `{"tag_name":"v0.1.0","draft":true,"assets":[{"name":"toolchain-manifest.json","size":128}]}`, fail: true},
		{name: "manifest tag mismatch", event: "push", manifest: `{"formatVersion":3,"tag":"v0.2.0","commit":"` + testCommitSRI + `"}`, fail: true},
		{name: "manifest commit mismatch", event: "push", manifest: `{"formatVersion":3,"tag":"v0.1.0","commit":"` + mustCommitSRI(strings.Repeat("f", 40)) + `"}`, fail: true},
		{name: "producer identity mismatch", event: "push", producerFails: true, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin, calls := filepath.Join(dir, "bin"), filepath.Join(dir, "calls")
			publisherTool(t, bin, "git", `
printf 'git %s\n' "$*" >> "$FAKE_CALLS"
if [ "$1" = clone ]; then
  mkdir -p "${!#}"
else
  printf '%s\n' "$FAKE_TAG_COMMIT"
fi
`)
			publisherTool(t, bin, "curl", `
while [ "$#" -gt 0 ]; do
  if [ "$1" = --output ]; then out=$2; shift; fi
  shift
done
printf '%s' '{"tag_name":"index","draft":false,"assets":[{"name":"index.json","size":32}]}' > "$out"
printf 200
`)
			publisherTool(t, bin, "go", `
printf 'go %s\n' "$*" >> "$FAKE_CALLS"
if [ "$FAKE_PRODUCER_FAILS" = yes ]; then exit 1; fi
while [ "$#" -gt 0 ]; do
  if [ "$1" = --out ]; then out=$2; shift; fi
  shift
done
printf '%s\n' '{"formatVersion":3,"builds":[{"commit":"`+testCommitSRI+`"}]}' > "$out"
`)
			publisherTool(t, bin, "gh", `
printf 'gh %s\n' "$*" >> "$FAKE_CALLS"
if [ "$1" = api ]; then
  printf '%s' "$FAKE_RELEASE"
elif [ "$2" = download ]; then
  while [ "$#" -gt 0 ]; do
    if [ "$1" = --dir ]; then out=$2; shift; fi
    if [ "$1" = --pattern ]; then pattern=$2; shift; fi
    shift
  done
  if [ "$pattern" = index.json ]; then
    printf '%s\n' '{"formatVersion":3,"builds":[]}' > "$out/$pattern"
  else
    printf '%s\n' "$FAKE_MANIFEST" > "$out/$pattern"
  fi
fi
`)
			commit := tc.commit
			if commit == "" {
				commit = testCommit
			}
			commitSRI := mustCommitSRI(commit)
			runCommit, tagCommit := tc.runCommit, tc.tagCommit
			if runCommit == "" {
				runCommit = commit
			}
			if tagCommit == "" {
				tagCommit = commit
			}
			release, manifest := tc.release, tc.manifest
			if release == "" {
				release = `{"tag_name":"v0.1.0","draft":false,"assets":[{"name":"toolchain-manifest.json","size":128}]}`
			}
			if manifest == "" {
				manifest = `{"formatVersion":3,"tag":"v0.1.0","commit":"` + commitSRI + `"}`
			}
			marker := filepath.Join(dir, "publication.json")
			writeFile(t, marker, `{"formatVersion":1,"tag":"v0.1.0","commit":"`+commitSRI+`"}`)
			producerFails := "no"
			if tc.producerFails {
				producerFails = "yes"
			}
			cmd := exec.Command("bash", script, "release", marker)
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"SOURCE_SHA="+runCommit, "SOURCE_EVENT="+tc.event, "RUNNER_TEMP="+dir, "GH_TOKEN=test-token",
				"FAKE_CALLS="+calls, "FAKE_TAG_COMMIT="+tagCommit, "FAKE_RELEASE="+release, "FAKE_MANIFEST="+manifest, "FAKE_PRODUCER_FAILS="+producerFails)
			output, err := cmd.CombinedOutput()
			if (err != nil) != tc.fail {
				t.Fatalf("error=%v output=%s", err, output)
			}
			data, err := os.ReadFile(calls)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			published := strings.Contains(string(data), "gh release upload index ")
			if published == tc.fail {
				t.Fatalf("publication calls: %s", data)
			}
			if !tc.fail {
				for _, arg := range []string{
					"git clone --quiet --depth 1 --branch v0.1.0 https://github.com/kigumi-dev/kigumi.git",
					"rev-parse refs/tags/v0.1.0^{commit}",
					"go run . toolchain-index --manifest ",
					"--manifest-url https://github.com/kigumi-dev/kigumi/releases/download/v0.1.0/toolchain-manifest.json",
					"--source-root ",
				} {
					if !strings.Contains(string(data), arg) {
						t.Fatalf("missing %q: %s", arg, data)
					}
				}
			}
		})
	}
}
