#!/usr/bin/env bash
# Fetch the pinned Zig through the normal automatic toolchain path.
set -euo pipefail

version=${1:-}
if [ -z "$version" ]; then
	echo "usage: .github/scripts/prefetch-zig.sh <version> [command...]" >&2
	exit 2
fi
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+([+-][0-9A-Za-z.+-]+)?$ ]]; then
	echo "prefetch-zig: invalid Zig version $version" >&2
	exit 2
fi
shift

if [ "$#" -eq 0 ]; then
	set -- go run .
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf 'Module { name: "ci-zig-setup" }\nToolchain {\n    kigumi: Kigumi { version: ">=0.1" }\n    zig: Zig { version: "%s" }\n}\n' "$version" >"$tmp/mod.kg"
printf 'fn main() {\n}\n' >"$tmp/main.kg"
cat >"$tmp/build.kg" <<'EOF'
import build from std/build

fn configure(b: build.Builder) -> Void! {
    _ = b.executable("setup", ".", b.request().target())?
}
EOF
"$@" build --plan --out-dir "$tmp/out" "$tmp" >/dev/null
