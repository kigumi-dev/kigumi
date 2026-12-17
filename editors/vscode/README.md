# Kigumi for Visual Studio Code

Syntax highlighting for `.kg` files and a client for the Kigumi language
server (`kigumi lsp`): diagnostics as you type, hover types, go to
definition, go to implementation, find all references, rename (`F2`),
quick fixes for diagnostics that carry one (unused import, missing `mut`,
unqualified variant, discarded `Result`), formatting, document and
workspace symbols (`Ctrl+T`), completion and checker-backed semantic
tokens (so a local shadowing a std name highlights as the local).

Diagnostics cover the whole workspace, not only open files: the extension
activates as soon as the workspace contains a `.kg` file, the server checks
the workspace module right after initialization, and it re-checks when
`.kg` files change on disk. Errors in files you never opened show up in the
Problems view and the explorer.

## Setup

The extension finds or installs the `kigumi` compiler itself (see
Toolchain below). To use your own build instead, run `go install .` in the
repository root and set `kigumi.serverPath` to the executable, or put it on
`PATH`.

To build the extension from the repository root: `pnpm install && pnpm build`
(the extension is a pnpm workspace package; esbuild bundles
`vscode-languageclient` into `out/extension.js`, so the `.vsix` carries no
`node_modules`). Then open `editors/vscode` in VS Code and press F5, or run
`pnpm package` and install the `.vsix` with `code --install-extension`.
`pnpm test` in `editors/vscode` runs the unit tests and the release metadata
contract test, which also needs Go 1.26. For an actual extension host, set
`KIGUMI_TEST_COMPILER` to an absolute compiler path and run `pnpm test:integration`.
`KIGUMI_VSCODE_TEST_VERSION` selects the VS Code version (default `1.85.2`);
Linux needs a display or `xvfb-run -a`. The test uses a temporary profile and
workspace and covers activation, symbols, concurrent restarts and diagnostics.

## Toolchain

A build is identified by its commit, shown as `<yyyy-mm-dd>-<12hex>` (UTC
commit date). The extension picks the compiler in this order:

1. `kigumi.serverPath`, when set. A path that does not exist is an error; it
   never falls back.
2. `kigumi.toolchain.mode = path`: `kigumi` from `PATH`, never downloaded.
3. `kigumi.toolchain.mode = managed`: a build installed by the extension.
4. `kigumi.toolchain.mode = auto` (default): `kigumi` on `PATH` if
   `kigumi version --json` satisfies the pin (`kigumi.toolchain.version`)
   and the `kigumi:` version in the workspace `mod.kg`; otherwise a build
   installed by the extension; otherwise an offer to install one.

A binary under `/nix/store` is shown as external and is never replaced or
updated. Managed builds live in the extension's global storage, at most five
are kept (the current, the previous and the pinned ones are never removed),
and each install is verified against the SHA-256 in the build manifest and
unpacked in a staging directory before it is moved into place. Before activation,
the binary must report the full commit hash, commit time and compatibility
version from the manifest, with no uncommitted changes.

An older binary without `version --json` is accepted only when no build is
pinned and `mod.kg` declares no `kigumi:` version. A `kigumi` on `PATH` that
is not executable or whose version probe times out (5 s) is never used in
`auto` mode; the install prompt says why it was ignored.

When the managed build is in use, the extension checks the build index at
activation when the last check is more than 24 hours old, and every 24 hours
after that (the time is recorded only after a successful fetch) and, depending on `kigumi.toolchain.autoUpdate`, asks or updates.
If the updated server fails to start (it exits, errors or takes more than 30 seconds
to complete `initialize`), the extension starts again with whatever the resolution order
then picks (normally the previous build, otherwise `PATH`) and skips the new
build for 24 hours; `Kigumi: Clear Toolchain Skip List` or installing that build again
clears the skip. A manual restart never triggers a rollback. An index whose
newest build is older than one seen before, or dated more than a day ahead,
is ignored; if the last seen build has been withdrawn from the index, the
index is accepted and the withdrawal is logged; `Kigumi: Reset Toolchain Index State` forgets what was seen.

`kigumi.toolchain.autoUpdate = auto` installs new builds without asking.
Builds and the index are not signed yet, so enable it only once signature
verification ships: until then whoever controls the index host can run code
on your machine, and the extension warns when it is set.

The index, manifests and archives must be served over https (redirects
included). Requests use `http.proxy` and `http.proxyStrictSSL` (or
`HTTPS_PROXY` / `ALL_PROXY`) through a built-in CONNECT client, because the
global `fetch` of the extension host does not guarantee proxy support. A
proxy URL without a scheme is taken as `http://`, `NO_PROXY` is honoured
(host names and domain suffixes, `*`; no CIDR ranges), and an `https://`
proxy is spoken to over TLS. Not supported: `http.proxyAuthorization`,
`http.systemCertificates` and the other VS Code certificate settings, so a
TLS-intercepting proxy whose CA is only known to VS Code fails the download.
Requests time out after 30 s without a response, 60 s overall for the index and
manifests, and 10 minutes for the archive. Index and manifest bodies are limited
to 1 MB. The archive is limited to the size declared in the manifest (at most
512 MB) and may expand to at most 1.25 times the declared unpacked size of the
binary plus 1 MB; only `kigumi`, `LICENSE` and `README` entries are accepted.
Every manifest must carry a SHA-256 and the unpacked size, and the index must
carry the SHA-256 of each manifest.

### Settings

| Setting | Default | Meaning |
|---|---|---|
| `kigumi.serverPath` | empty | Explicit executable; wins over everything. |
| `kigumi.toolchain.mode` | `auto` | `auto`, `managed` or `path`. |
| `kigumi.toolchain.channel` | `builds` | `builds` follows every published build, `releases` only tagged ones. |
| `kigumi.toolchain.autoUpdate` | `prompt` | `prompt`, `auto` or `off`. `auto` should wait for signed builds. Ignored while a build is pinned. |
| `kigumi.toolchain.version` | `latest` | `latest` or a commit hash (4 or more digits). A pinned build is never updated. |
| `kigumi.toolchain.indexUrl` | empty | Build index URL; empty means the official index. |
| `kigumi.stdRoot` | empty | std directory for a `PATH` or `serverPath` binary; managed builds embed std. |
| `kigumi.trace.server` | `off` | Trace the language server protocol. |

### Commands

- `Kigumi: Install Toolchain` installs the newest build and switches to it.
- `Kigumi: Update Toolchain` checks for a newer build now.
- `Kigumi: Select Toolchain Version` picks `latest` or a specific build
  (downloading it if needed) and records it in `kigumi.toolchain.version`.
- `Kigumi: Uninstall Toolchain Version` removes an installed build.
- `Kigumi: Clear Toolchain Skip List` and `Kigumi: Reset Toolchain Index State`
  forget skipped builds and the last seen index head.
- `Kigumi: Show Toolchain` prints the resolution and the installed builds.
  The status bar item shows the build in use and opens the same view.
- `Kigumi: Restart Language Server`, `Kigumi: Show Language Server Log`.

The "Kigumi Language Server" output channel (View > Output) collects the
server's log messages: the workspace and std root it picked, a warning when
the std stubs are missing, module load and checker failures, and anything
the server prints to stderr. Set `kigumi.trace.server` to `messages` or
`verbose` to see the LSP traffic there too.
