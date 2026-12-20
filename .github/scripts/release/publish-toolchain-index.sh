#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: publish-toolchain-index.sh source <clean-checkout> | release <publication.json>" >&2
  exit 1
fi
: "${GH_TOKEN:?GH_TOKEN is required}"
: "${SOURCE_SHA:?SOURCE_SHA is required}"
: "${RUNNER_TEMP:?RUNNER_TEMP is required}"
if [[ ! "$SOURCE_SHA" =~ ^[0-9a-f]{40}$ ]] && [[ ! "$SOURCE_SHA" =~ ^[0-9a-f]{64}$ ]]; then
  echo "SOURCE_SHA must be a full commit hash" >&2
  exit 1
fi

commit_hex() {
  local commit=$1 algorithm=${1%%-*} text=${1#*-} hex want
  case "$algorithm" in
    sha1) want=40 ;;
    sha256) want=64 ;;
    *) echo "commit must be a sha1 or sha256 SRI digest" >&2; return 1 ;;
  esac
  hex=$(printf '%s' "$text" | base64 --decode | od -An -v -tx1 | tr -d ' \n')
  if [ "${#hex}" -ne "$want" ]; then
    echo "commit is not a canonical SRI digest" >&2
    return 1
  fi
  printf '%s\n' "$hex"
}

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
      (.commit | type == "string" and test("^sha1-[A-Za-z0-9+/]{27}=$|^sha256-[A-Za-z0-9+/]{43}=$"))' "$2" >/dev/null
    tag=$(jq -r .tag "$2")
    commit=$(jq -r .commit "$2")
    commit_sha=$(commit_hex "$commit")
    case "${SOURCE_EVENT:-}" in
      push) test "$commit_sha" = "$SOURCE_SHA" ;;
      workflow_dispatch) ;;
      *) echo "unsupported release workflow event" >&2; exit 1 ;;
    esac
    git clone --quiet --depth 1 --branch "$tag" "https://github.com/$repository.git" "$work_dir/source"
    test "$(git -C "$work_dir/source" rev-parse "refs/tags/$tag^{commit}")" = "$commit_sha"
    test "$(git -C "$work_dir/source" rev-parse HEAD)" = "$commit_sha"
    gh api "repos/$repository/releases/tags/$tag" > "$work_dir/binary-release.json"
    jq -e --arg tag "$tag" '.tag_name == $tag and .draft == false and
      ([.assets[] | select(.name == "toolchain-manifest.json")] |
        length == 1 and .[0].size > 0 and .[0].size <= 1048576)' \
      "$work_dir/binary-release.json" >/dev/null
    gh release download "$tag" --repo "$repository" --pattern toolchain-manifest.json --dir "$work_dir"
    jq -e --arg commit "$commit" --arg tag "$tag" '.formatVersion == 3 and .commit == $commit and .tag == $tag and
      (.commit | type == "string" and test("^sha1-[A-Za-z0-9+/]{27}=$|^sha256-[A-Za-z0-9+/]{43}=$"))' \
      "$work_dir/toolchain-manifest.json" >/dev/null
    producer=(toolchain-index --manifest "$work_dir/toolchain-manifest.json"
      --manifest-url "https://github.com/$repository/releases/download/$tag/toolchain-manifest.json"
      --source-root "$work_dir/source")
    SOURCE_SHA=$commit_sha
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
recover_draft=false
case "$status" in
  404)
    # The tag endpoint does not expose drafts. Scan releases so an
    # interrupted bootstrap draft can be recovered instead of blocking on a
    # duplicate "index" tag.
    page=1
    while :; do
      list_status=$(curl --silent --show-error --retry 3 --retry-delay 2 \
        --connect-timeout 20 --max-time 60 \
        --header "Accept: application/vnd.github+json" \
        --header "Authorization: Bearer $GH_TOKEN" \
        --header "X-GitHub-Api-Version: 2022-11-28" \
        --output "$work_dir/release-list.json" --write-out '%{http_code}' \
        "https://api.github.com/repos/$repository/releases?per_page=100&page=$page")
      if [ "$list_status" != 200 ]; then
        echo "index release lookup failed with HTTP $status (list HTTP $list_status)" >&2
        exit 1
      fi
      matches=$(jq '[.[] | select(.tag_name == "index")] | length' "$work_dir/release-list.json")
      if [ "$matches" -gt 1 ]; then
        echo "multiple index releases found; refusing to guess which one to update" >&2
        exit 1
      fi
      if [ "$matches" = 1 ]; then
        jq '.[] | select(.tag_name == "index")' "$work_dir/release-list.json" > "$work_dir/release.json"
        status=200
        break
      fi
      if [ "$(jq 'length' "$work_dir/release-list.json")" -lt 100 ]; then
        break
      fi
      page=$((page + 1))
    done
    ;;
  200) ;;
  *) echo "index release lookup failed with HTTP $status" >&2; exit 1 ;;
esac

if [ "$status" = 200 ]; then
  jq -e '.tag_name == "index" and .immutable != true' "$work_dir/release.json" >/dev/null || {
    echo "existing index release is immutable or has an unexpected tag; refusing to discard its history" >&2
    exit 1
  }
  draft=$(jq -r '.draft == true' "$work_dir/release.json")
  asset_count=$(jq -r '(.assets // []) | length' "$work_dir/release.json")
  usable_index=$(jq -r '
    ([ (.assets // [])[] | select(.name == "index.json") ]) as $assets |
    (($assets | length) == 1) and
    (($assets[0].size | type) == "number") and
    ($assets[0].size > 0) and
    ($assets[0].size <= 1048576)
  ' "$work_dir/release.json")
  if [ "$draft" = true ]; then
    # A draft is an unpublished interrupted bootstrap (or a previous
    # upload/publish failure). Preserve a usable asset as --previous; only an
    # assetless draft bootstraps from empty history, and a malformed asset
    # stops instead of silently replacing history.
    recover_draft=true
    if [ "$asset_count" -eq 0 ]; then
      :
    elif [ "$usable_index" = true ]; then
      mkdir "$work_dir/previous"
      gh release download index --repo "$repository" --pattern index.json --dir "$work_dir/previous"
      previous=(--previous "$work_dir/previous/index.json")
    else
      echo "draft index release has a malformed index.json asset; refusing to discard its history" >&2
      exit 1
    fi
  else
    if [ "$usable_index" != true ]; then
      echo "existing index release has no usable index.json; refusing to discard its history" >&2
      exit 1
    fi
    mkdir "$work_dir/previous"
    gh release download index --repo "$repository" --pattern index.json --dir "$work_dir/previous"
    previous=(--previous "$work_dir/previous/index.json")
  fi
fi

cd "$publisher_root"
GOWORK=off go run . "${producer[@]}" \
  "${previous[@]}" --out "$work_dir/index.json"

if [ "$status" = 404 ]; then
  gh release create index "$work_dir/index.json" --repo "$repository" \
    --target "$SOURCE_SHA" --title "Kigumi toolchain index" --latest=false --draft \
    --notes "Toolchain build metadata. This release keeps one updated index.json asset."
  gh release edit index --repo "$repository" --draft=false --latest=false
elif [ "$recover_draft" = true ]; then
  gh release upload index "$work_dir/index.json" --repo "$repository" --clobber
  gh release edit index --repo "$repository" --draft=false --latest=false
elif ! cmp -s "$work_dir/previous/index.json" "$work_dir/index.json"; then
  gh release upload index "$work_dir/index.json" --repo "$repository" --clobber
fi
