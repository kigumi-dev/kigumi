# Release metadata

Run these commands in `.github/scripts/release` with Go 1.26. `generate` and
`verify` retain the tagged release's v1 manifest contract with SRI commits and
sha256 digests. The compiler manager uses a v3 toolchain manifest containing
binary archives. The build index is formatVersion 3 with SRI commits, manifest
digests and archive digests.

For each built target, place an archive named
`kigumi_YYYYMMDD-<commit12>_<os>_<arch>.tar.gz` in the distribution directory.
The date is the source commit's UTC committer date and `<commit12>` is the
first 12 lowercase hex digits of the commit. Each archive must contain one
`kigumi` (`kigumi.exe` on Windows), optionally LICENSE and README files,
at its root or under one directory. Links, duplicate binaries and unrelated
files are rejected. `targets.txt` lists exactly the targets built for this run.

```sh
go run . toolchain-manifest \
  --root ../../.. --dir "$TOOLCHAIN_DIST" \
  --commit "$SOURCE_COMMIT" --commit-time "$SOURCE_COMMIT_TIME" \
  --targets-file targets.txt --out "$TOOLCHAIN_DIST/toolchain-manifest.json"

go run . toolchain-index \
  --manifest "$TOOLCHAIN_DIST/toolchain-manifest.json" \
  --manifest-url "$PUBLISHED_MANIFEST_URL" \
  --out "$TOOLCHAIN_DIST/index.json"
```

`SOURCE_COMMIT` is the full 40- or 64-digit lowercase hex commit from Git, or
its canonical SRI commit form. JSON metadata records the SRI commit
(`sha1-<base64>` or `sha256-<base64>`). `SOURCE_COMMIT_TIME` is UTC RFC3339
with whole seconds, such as `2026-12-15T10:11:12Z`. Compatibility comes from
the source's `version.go`. `--tag` is optional; when present it must match that
source's release version. Use
`--release-base-url https://github.com/kigumi-dev/kigumi/releases/download/$TAG`
with `--tag` to inspect existing `kigumi_<version>_<os>_<arch>.tar.gz` archives.
The manifest keeps the build identity in `asset.name` and points `asset.url` to
the existing archive; no second archive is created.

The producer measures each binary's unpacked size and hashes the actual archives
as `sha256-<base64>` SRI digests. The index hashes the exact manifest bytes as a
`sha256-<base64>` SRI digest.

Pass `--previous old-index.json` to merge an existing index. Entries are ordered
by commit time and then hash, newest first. Identical entries are idempotent.
The same commit must have the same commit time and compatibility. A binary
entry replaces its source entry; adding a source entry never replaces a binary.
Conflicting binary metadata and unknown format versions are errors. Each
commit appears once. Existing formatVersion 1 and 2 indexes are migrated to
formatVersion 3 on read (hex commits and SHA256 digests become SRI); unknown
versions are rejected without rewriting the output. Output replacement is
atomic and limited to 1 MiB, as required by the consumer. Exceeding the limit
fails without pruning.

For development builds, generate source metadata from a clean checkout:

```sh
go run . source-index \
  --root "$SOURCE_CHECKOUT" --previous "$OLD_INDEX" --out "$NEW_INDEX"
```

Omit `--previous` for the first index. Keep output outside the source checkout.
The command reads HEAD, its UTC committer time and the compatibility constant
from `version.go`. Modified, staged and untracked files are rejected. The
commit must contain a regular, tracked `.kigumi-toolchain-build.json` no larger
than 64 KiB. The producer checks recipe formatVersion 1, tools/steps, their field
types and tool references; downstream consumers validate detailed recipe policy.
Neither the recipe nor source code is executed by metadata generation.

```json
{
  "formatVersion": 3,
  "builds": [{
    "commit": "sha1-ASNFZ4mrze8BI0VniavN7wEjRWc=",
    "commitTime": "2026-12-15T10:11:12Z",
    "compat": "0.1",
    "source": {"repository": "https://github.com/kigumi-dev/kigumi.git"}
  }]
}
```

Source entries have no tag, manifest URL, manifest hash or platform list. The
recipe belongs to the selected commit, so older builds keep their build steps
when the recipe later changes. Commits without a recipe cannot be advertised
as source builds. Tagged binary builds use `toolchain-manifest` and then
`toolchain-index --previous` to promote the same identity without duplicates.

These Go commands only write local metadata. The build pipeline must still prove
that the archives came from the declared clean commit; metadata generation
does not execute or attest the binaries. Before activating a compiler, the
compiler manager verifies its reported full commit, time, compatibility and
clean status. Signing, index generations and retention remain separate work.

`release.yml` creates the v3 compiler manifest before provenance, the release
manifest and SHA256SUMS. The v3 manifest is included in those records and the
build attestation. Bundles without it remain valid. The verify command also
checks its archive digest, packed and unpacked size, identity and target list.
Existing archive names are preserved.

`toolchain-index.yml` publishes source entries after successful `ci` runs for
pushes to the official repository's `master`. It executes the publisher from
the trusted default branch and reads the successful CI checkout only as data.
The shared `toolchain-index-publication` concurrency group uses `queue: max`
to serialize updates without replacing the ordinary single pending run.
GitHub limits this queue to 100 pending jobs.

`publish-toolchain-index.sh` creates only the fixed `index` release and tag on its
first successful update, with `--latest=false`. Later updates replace only
`index.json`; they create no per-commit releases or tags. The consumer URL stays
`https://github.com/kigumi-dev/kigumi/releases/download/index/index.json`.
Identical merged JSON does not trigger an upload. HTTP errors, failed downloads
and missing assets on an existing release stop the update without resetting
history. A draft with a usable `index.json` asset is completed from that asset
as the previous index; a malformed draft asset stops the update, and only an
assetless draft bootstraps from empty history. The fixed index release must
allow asset updates. GitHub CLI's
`--clobber` deletes the old asset before uploading its replacement; restore a
missing asset from the last index if an upload fails. Local JSON generation is
atomic, but the release-asset replacement is not.

The same writer handles successful `release` runs using a small artifact that
is emitted only after the GitHub release was created. A dry run without this
artifact leaves the index unchanged. The publisher reads the artifact as data,
clones the official tag, checks its full commit, downloads the published v3
manifest, then verifies its commit, committer time, compatibility and tag against
the clean checkout. Tag pushes must also match the workflow run commit. Manual
dispatches may run from a different branch while selecting an existing tag.
The publisher still executes only code from the trusted default branch.

The writer needs `contents: write` for the index and `actions: read` for the
publication artifact. Formal releases may be immutable, but the fixed index
release must remain mutable. An immutable index is rejected before uploading.
Source and binary publication share one queue, preserving promotion regardless
of their completion order. Failed index jobs can be rerun; publication is
idempotent. No workflow or external publication is invoked by the local tools.

`go test ./...` checks release bundles, source generation, recipe requirements,
binary promotion and rejection cases. Publisher tests replace curl, gh and go
with local fixtures; they make no network calls or release changes.
