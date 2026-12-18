#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: publish-toolchain-index.sh source <clean-checkout> | release <publication.json>" >&2
  exit 1
fi
: "${GH_TOKEN:?GH_TOKEN is required}"
: "${SOURCE_SHA:?SOURCE_SHA is required}"
: "${RUNNER_TEMP:?RUNNER_TEMP is required}"
if [[ ! "$SOURCE_SHA" =~ ^[0-9a-f]{40}$ ]]; then
  echo "SOURCE_SHA must be a full commit hash" >&2
  exit 1
fi

publisher_root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
work_dir=$(mktemp -d "$RUNNER_TEMP/toolchain-index.XXXXXX")
trap 'rm -rf -- "$work_dir"' EXIT
repository=kigumi-dev/kigumi

case "$1" in
  source)
    source_root=$(realpath "$2")
    if [ "$(git -C "$source_root" rev-parse HEAD)" != "$SOURCE_SHA" ]; then
      echo "source checkout does not match the successful CI commit" >&2
      exit 1
    fi
    producer=(source-index --root "$source_root")
    ;;
  release)
    test "$(wc -c < "$2")" -le 4096
    jq -e '.formatVersion == 1 and (.tag | type == "string" and test("^v[0-9][0-9A-Za-z._+-]*$")) and
      (.commit | type == "string" and test("^[0-9a-f]{40}$"))' "$2" >/dev/null
    tag=$(jq -r .tag "$2")
    commit=$(jq -r .commit "$2")
    case "${SOURCE_EVENT:-}" in
      push) test "$commit" = "$SOURCE_SHA" ;;
      workflow_dispatch) ;;
      *) echo "unsupported release workflow event" >&2; exit 1 ;;
    esac
    git clone --quiet --depth 1 --branch "$tag" "https://github.com/$repository.git" "$work_dir/source"
    test "$(git -C "$work_dir/source" rev-parse "refs/tags/$tag^{commit}")" = "$commit"
    test "$(git -C "$work_dir/source" rev-parse HEAD)" = "$commit"
    gh api "repos/$repository/releases/tags/$tag" > "$work_dir/binary-release.json"
    jq -e --arg tag "$tag" '.tag_name == $tag and .draft == false and
      ([.assets[] | select(.name == "toolchain-manifest.json")] |
        length == 1 and .[0].size > 0 and .[0].size <= 1048576)' \
      "$work_dir/binary-release.json" >/dev/null
    gh release download "$tag" --repo "$repository" --pattern toolchain-manifest.json --dir "$work_dir"
    jq -e --arg commit "$commit" --arg tag "$tag" '.commit == $commit and .tag == $tag' \
      "$work_dir/toolchain-manifest.json" >/dev/null
    producer=(toolchain-index --manifest "$work_dir/toolchain-manifest.json"
      --manifest-url "https://github.com/$repository/releases/download/$tag/toolchain-manifest.json"
      --source-root "$work_dir/source")
    SOURCE_SHA=$commit
    ;;
  *) echo "unknown index source: $1" >&2; exit 1 ;;
esac

status=$(curl --silent --show-error --retry 3 --retry-delay 2 \
  --connect-timeout 20 --max-time 60 \
  --header "Accept: application/vnd.github+json" \
  --header "Authorization: Bearer $GH_TOKEN" \
  --header "X-GitHub-Api-Version: 2022-11-28" \
  --output "$work_dir/release.json" --write-out '%{http_code}' \
  "https://api.github.com/repos/$repository/releases/tags/index")

previous=()
case "$status" in
  200)
    jq -e '.tag_name == "index" and .draft == false and .immutable != true and
      ([.assets[] | select(.name == "index.json")] |
        length == 1 and .[0].size > 0 and .[0].size <= 1048576)' \
      "$work_dir/release.json" >/dev/null || {
        echo "existing index release is immutable or has no usable index.json; refusing to discard its history" >&2
        exit 1
      }
    mkdir "$work_dir/previous"
    gh release download index --repo "$repository" --pattern index.json --dir "$work_dir/previous"
    previous=(--previous "$work_dir/previous/index.json")
    ;;
  404) ;;
  *) echo "index release lookup failed with HTTP $status" >&2; exit 1 ;;
esac

cd "$publisher_root"
GOWORK=off go run . "${producer[@]}" \
  "${previous[@]}" --out "$work_dir/index.json"

if [ "$status" = 404 ]; then
  gh release create index "$work_dir/index.json" --repo "$repository" \
    --target "$SOURCE_SHA" --title "Kigumi toolchain index" --latest=false \
    --notes "Toolchain build metadata. This release keeps one updated index.json asset."
elif ! cmp -s "$work_dir/previous/index.json" "$work_dir/index.json"; then
  gh release upload index "$work_dir/index.json" --repo "$repository" --clobber
fi
