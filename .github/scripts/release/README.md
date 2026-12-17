# Release metadata

Run these commands in `.github/scripts/release` with Go 1.26. `generate` and
`verify` retain the tagged release's v1 manifest contract. The compiler manager
uses a separate v2 manifest containing binary archives and a v1 build index.

For each built target, place an archive named
`kigumi_YYYYMMDD-<commit12>_<os>_<arch>.tar.gz` in the distribution directory.
The date is the source commit's UTC committer date. Each archive must contain
one `kigumi` (`kigumi.exe` on Windows), optionally LICENSE and README files,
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

`SOURCE_COMMIT` is the full 40-digit hash. `SOURCE_COMMIT_TIME` is UTC RFC3339
with whole seconds, such as `2026-12-15T10:11:12Z`. Compatibility comes from
the source's `version.go`. `--tag` is optional; when present it must match that
source's release version. The producer measures each binary's unpacked size
and hashes the actual archives. The index hashes the exact manifest bytes.

Pass `--previous old-index.json` to merge an existing index. Entries are ordered
by commit time and then hash, newest first. Identical entries are idempotent;
conflicting metadata for one commit and unknown format versions are errors.
Output replacement is atomic and limited to 1 MiB, as required by the consumer.

These commands only write local metadata. The build pipeline must still prove
that the archives came from the declared clean commit; metadata generation
does not execute or attest the binaries. Before activating a compiler, the
extension verifies its reported full commit, time, compatibility and clean
status. Signing, index generations, publication and retention remain separate
work; the existing tag workflow does not publish this new index automatically.

`go test ./...` checks generation and rejection cases. The extension's
`release_contract.test.ts` invokes both commands, then loads the index and
manifest through the production consumer and installs the resulting archive.
