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
Toolchain below). Development builds need Git and the tools named by that
commit's build recipe on `PATH` (currently Go). In Remote SSH, WSL or a
container, install them in that environment. The extension does not install
or update Go or Git. To use your own build instead, run `go install .` in the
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
2. `kigumi.toolchain.mode = path`: `kigumi` from `PATH`, without fetching
   or building a compiler.
3. `kigumi.toolchain.mode = managed`: a build installed by the extension.
4. `kigumi.toolchain.mode = auto` (default): `kigumi` on `PATH` if
   `kigumi version --json` satisfies the pin (`kigumi.toolchain.version`)
   and the `kigumi:` version in the workspace `mod.kg`; otherwise a build
   installed by the extension; otherwise an offer to install one.

Managed development builds are fetched from the HTTPS Git repository and
built at the exact commit listed in the index. Each commit's root
`.kigumi-toolchain-build.json` supplies the build steps; the extension does
not hard-code the compiler's Go build command. The recipe declares its tools,
argument arrays and environment variables, and runs each step without a shell.
An unsupported recipe version asks you to update the extension. A commit
without a recipe needs a published binary or a manual build through `PATH`
or `kigumi.serverPath`.
See [build recipes](BUILD_RECIPES.md) for the format and compatibility rules.

Before building, the extension checks that Git and the recipe's tools exist
on `PATH`; it does not compare their versions. Missing tools produce installation
guidance. Go runs with `GOTOOLCHAIN=local`, so it cannot download a newer Go
toolchain automatically. Build dependencies may still be downloaded. If the
installed tools are too old or the build fails, the error is shown and the
previous compiler stays selected.

Official releases use the existing HTTPS binary downloads. The extension
checks each manifest's SHA-256 and the archive's SHA-256 and unpacks it in a
staging directory. Both source-built and downloaded binaries must report the
index's full commit hash, commit time and compatibility version with no
uncommitted changes before activation. Index format 2 supports source entries;
existing format 1 binary indexes remain supported.

A binary under `/nix/store` is shown as external and is never replaced or
updated. Managed binaries, source checkouts, temporary files and build caches
live in the extension's global storage on the machine running the extension
host. With Remote SSH, WSL or a container, that is the remote environment.
Checkouts and temporary build files are removed after success or failure.
At most five installed binaries are kept; the current, previous and pinned
ones are protected. The shared Go caches live under `toolchains/.build-cache`
and are separate from this binary retention limit; cache size limits and a
cache removal command are not provided yet.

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

The index, binary manifests and archives must be served over https (redirects
included). These requests use `http.proxy` and `http.proxyStrictSSL` (or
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
carry the SHA-256 of each binary manifest. Source entries instead name an HTTPS
Git repository. Git fetches and recipe steps use inherited proxy environment
variables rather than the extension's CONNECT client or VS Code's proxy
settings. Git's system and global configuration files are not used for these
fetches. Go dependency downloads may contact module proxies and checksum
databases.

### Settings

| Setting | Default | Meaning |
|---|---|---|
| `kigumi.serverPath` | empty | Explicit executable; wins over everything. |
| `kigumi.toolchain.mode` | `auto` | `auto`, `managed` or `path`. |
| `kigumi.toolchain.channel` | `builds` | `builds` includes development commits built locally; `releases` selects tagged binary releases. |
| `kigumi.toolchain.autoUpdate` | `prompt` | `prompt`, `auto` or `off`. `auto` should wait for signed builds. Ignored while a build is pinned. |
| `kigumi.toolchain.version` | `latest` | `latest` or a commit hash (4 or more digits). A pinned build is never updated. |
| `kigumi.toolchain.indexUrl` | empty | Build index URL; empty means the official index. |
| `kigumi.stdRoot` | empty | std directory for a `PATH` or `serverPath` binary; managed builds embed std. |
| `kigumi.trace.server` | `off` | Trace the language server protocol. |

### Commands

- `Kigumi: Install Toolchain` installs the newest build and switches to it.
- `Kigumi: Update Toolchain` checks for a newer build now.
- `Kigumi: Select Toolchain Version` picks `latest` or a specific build
  (fetching or building it if needed) and records it in `kigumi.toolchain.version`.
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
