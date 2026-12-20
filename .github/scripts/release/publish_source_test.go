package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func publisherTool(t *testing.T, dir, name, body string) {
	t.Helper()
	file := filepath.Join(dir, name)
	writeFile(t, file, "#!/usr/bin/env bash\nset -euo pipefail\n"+body)
	if err := os.Chmod(file, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestSourceIndexPublisher(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is required by the publisher")
	}
	script, err := filepath.Abs("publish-toolchain-index.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name          string
		status        string
		release       string
		releaseList   string
		same          bool
		downloadFails bool
		producerFails bool
		wantPrevious  bool
		want          string
		wantEdit      bool
		fail          bool
	}{
		{name: "first release", status: "404", want: "release create index", wantEdit: true},
		{name: "existing release", status: "200", wantPrevious: true, want: "release upload index"},
		{name: "unchanged", status: "200", same: true, wantPrevious: true},
		{name: "recover assetless draft", status: "404", releaseList: `[{"tag_name":"index","draft":true}]`, want: "release upload index", wantEdit: true},
		{name: "recover draft index", status: "404", releaseList: `[{"tag_name":"index","draft":true,"assets":[{"name":"index.json","size":32}]}]`, wantPrevious: true, want: "release upload index", wantEdit: true},
		{name: "recover draft zero size", status: "404", releaseList: `[{"tag_name":"index","draft":true,"assets":[{"name":"index.json","size":0}]}]`, fail: true},
		{name: "recover draft oversized", status: "404", releaseList: `[{"tag_name":"index","draft":true,"assets":[{"name":"index.json","size":1048577}]}]`, fail: true},
		{name: "recover draft duplicate index", status: "404", releaseList: `[{"tag_name":"index","draft":true,"assets":[{"name":"index.json","size":32},{"name":"index.json","size":32}]}]`, fail: true},
		{name: "recover draft unrelated asset", status: "404", releaseList: `[{"tag_name":"index","draft":true,"assets":[{"name":"other.json","size":32}]}]`, fail: true},
		{name: "recover draft download failure", status: "404", releaseList: `[{"tag_name":"index","draft":true,"assets":[{"name":"index.json","size":32}]}]`, downloadFails: true, fail: true},
		{name: "auth failure", status: "403", fail: true},
		{name: "server failure", status: "500", fail: true},
		{name: "missing index", status: "200", release: `{"tag_name":"index","draft":false,"assets":[]}`, fail: true},
		{name: "immutable index", status: "200", release: `{"tag_name":"index","draft":false,"immutable":true,"assets":[{"name":"index.json","size":32}]}`, fail: true},
		{name: "download failure", status: "200", downloadFails: true, fail: true},
		{name: "invalid source", status: "404", producerFails: true, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			calls := filepath.Join(dir, "calls")
			publisherTool(t, bin, "git", `printf '%s\n' "$SOURCE_SHA"`)
			publisherTool(t, bin, "curl", `
args="$*"
while [ "$#" -gt 0 ]; do
  if [ "$1" = --output ]; then out=$2; shift; fi
  shift
done
case "$args" in
  *"/releases?"*)
    printf '%s' "${FAKE_RELEASE_LIST:-[]}" > "$out"
    printf 200
    ;;
  *)
    printf '%s' "$FAKE_RELEASE" > "$out"
    printf '%s' "$FAKE_STATUS"
    ;;
esac
`)
			publisherTool(t, bin, "go", `
printf 'producer %s\n' "$*" >> "$FAKE_CALLS"
if [ "$FAKE_PRODUCER_FAILS" = yes ]; then exit 1; fi
while [ "$#" -gt 0 ]; do
  if [ "$1" = --out ]; then out=$2; shift; fi
  shift
done
printf '%s\n' "$FAKE_NEXT" > "$out"
`)
			publisherTool(t, bin, "gh", `
printf '%s\n' "$*" >> "$FAKE_CALLS"
if [ "$2" = download ]; then
  if [ "$FAKE_DOWNLOAD_FAILS" = yes ]; then exit 1; fi
  while [ "$#" -gt 0 ]; do
    if [ "$1" = --dir ]; then out=$2; shift; fi
    shift
  done
  printf '%s\n' "$FAKE_PREVIOUS" > "$out/index.json"
fi
`)
			release := tc.release
			if release == "" {
				release = `{"tag_name":"index","draft":false,"assets":[{"name":"index.json","size":32}]}`
			}
			previous, next := `{"formatVersion":3,"builds":[]}`, `{"formatVersion":3,"builds":[{"commit":"`+testCommitSRI+`"}]}`
			if tc.same {
				next = previous
			}
			yes := func(b bool) string {
				if b {
					return "yes"
				}
				return "no"
			}
			cmd := exec.Command("bash", script, "source", dir)
			cmd.Env = append(os.Environ(),
				"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"SOURCE_SHA="+testCommit, "RUNNER_TEMP="+dir, "GH_TOKEN=test-token",
				"FAKE_STATUS="+tc.status, "FAKE_RELEASE="+release, "FAKE_RELEASE_LIST="+tc.releaseList,
				"FAKE_CALLS="+calls,
				"FAKE_NEXT="+next, "FAKE_PREVIOUS="+previous,
				"FAKE_DOWNLOAD_FAILS="+yes(tc.downloadFails), "FAKE_PRODUCER_FAILS="+yes(tc.producerFails))
			output, err := cmd.CombinedOutput()
			if (err != nil) != tc.fail {
				t.Fatalf("publisher error=%v output=%s", err, output)
			}
			data, err := os.ReadFile(calls)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			published := []string{}
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "release create") || strings.HasPrefix(line, "release upload") {
					published = append(published, line)
				}
			}
			if tc.want == "" && len(published) != 0 {
				t.Fatalf("unexpected publication: %v", published)
			}
			if tc.want != "" && (len(published) != 1 || !strings.HasPrefix(published[0], tc.want+" ")) {
				t.Fatalf("publication calls: %v", published)
			}
			if len(published) == 1 && (!strings.Contains(published[0], "--repo kigumi-dev/kigumi") || strings.Contains(published[0], "--prerelease")) {
				t.Fatalf("publication target: %v", published)
			}
			if strings.HasPrefix(tc.want, "release create") && (!strings.Contains(published[0], "--latest=false") || !strings.Contains(published[0], "--target "+testCommit)) {
				t.Fatalf("index release identity: %v", published)
			}
			edited := strings.Contains(string(data), "release edit index --repo kigumi-dev/kigumi --draft=false --latest=false")
			if edited != tc.wantEdit {
				t.Fatalf("draft publication edit = %v, want %v: %s", edited, tc.wantEdit, data)
			}
			previousPassed := strings.Contains(string(data), "producer ") && strings.Contains(string(data), "--previous ")
			if previousPassed != tc.wantPrevious {
				t.Fatalf("previous index passed = %v, want %v: %s", previousPassed, tc.wantPrevious, data)
			}
			if tc.wantPrevious && !strings.Contains(string(data), "release download index --repo kigumi-dev/kigumi --pattern index.json") {
				t.Fatalf("previous index was not downloaded: %s", data)
			}
		})
	}
}
