# Compiler build recipes

Each development commit carries `.kigumi-toolchain-build.json` at the repository
root. The extension fetches the selected commit before reading its recipe, so
pinning an older compiler also selects its older build instructions. The index
names the repository, commit, commit time and compatibility version; it does not
carry executable build commands.

The current recipe uses Go. A later commit can change its arguments, add steps,
or use another compiler without updating the extension:

```json
{
    "formatVersion": 1,
    "tools": ["go"],
    "steps": [{
        "tool": "go",
        "args": ["build", "-mod=readonly", "-trimpath", "-buildvcs=true", "-p", "1", "-o", "${output}", "."],
        "env": { "CGO_ENABLED": "0" }
    }]
}
```

Git is required to fetch the source. Every name in `tools` is looked up on
`PATH` before running the recipe. The extension neither checks tool versions nor
installs tools. A missing tool is reported by name; a tool that is too old fails
with its own build diagnostic. Go's automatic toolchain downloads are disabled
with `GOTOOLCHAIN=local`.

Steps run in order. `tool` must name a declared executable, `args` is an array,
and `env` optionally supplies environment variables for that step. No shell
parses these arguments. For conditional or complex builds, declare a script
interpreter in `tools` and run a script from the same source commit.

| Variable | Value |
|---|---|
| `${source}` | Checkout of the requested commit |
| `${work}` | Temporary build directory |
| `${cache}` | Shared cache under the extension's storage |
| `${output}` | Required path of the resulting compiler executable |
| `${os}`, `${arch}` | Host platform, such as `windows` and `amd64` |

Variables expand in arguments, `cwd` and environment values, preserving each
argument as one string even when paths contain spaces. `cwd` defaults to the
source checkout and must stay within the source or work directory. Generated
files belong under `${work}` and the final executable goes at `${output}`.
The checkout must still be clean after the build.

The extension reserves `PATH`, `GOTOOLCHAIN`, `GOCACHE`, `GOMODCACHE`, `GOPATH`,
`GOTMPDIR`, `GOWORK`, `GOENV`, `GOFLAGS`, `GOOS` and `GOARCH`. A recipe cannot
override these variables. Its Go caches and temporary files stay inside the
extension's storage; the current build uses the host platform.

`formatVersion` describes the recipe format, independently of the compiler's
version. Changing commands or tools within format 1 needs only a new source
commit. New execution semantics require a new format version and extension
support. An unknown format produces an extension-update message before running
any build step. A missing recipe produces a manual-build or published-binary
message; the extension does not guess a command for older commits.

Every build must support `version --json` and report the selected commit,
committer time, compatibility version and a clean source tree. The extension
checks these before activating it. A recipe change must preserve that protocol;
changing the protocol requires a coordinated extension update. The compiler's
identity is its source commit, not a claim that different installed toolchains
produce byte-identical binaries.

The source fetch and build share a ten-minute deadline. Cancellation stops the
process tree. Failed builds keep the previous compiler selected and remove the
temporary checkout. Existing downloaded releases use their binary manifests and
do not need a recipe or build tools.
