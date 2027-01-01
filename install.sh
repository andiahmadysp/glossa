#!/bin/sh
# Download the latest glossa release, check it, and install it to ~/.local/bin.
# Set GLOSSA_BIN_DIR to install somewhere else.
set -eu

base="${GLOSSA_RELEASE_URL:-https://github.com/andiahmadysp/glossa/releases/latest/download}"
dir="${GLOSSA_BIN_DIR:-$HOME/.local/bin}"

fail() {
	echo "install: $1" >&2
	exit 1
}

case "$(uname -s)" in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) fail "this script covers macOS and Linux. For Windows, take the zip from the releases page." ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "no build for $(uname -m). Install with Go instead: go install github.com/andiahmadysp/glossa@latest" ;;
esac

file="glossa_${os}_${arch}.tar.gz"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

curl -fsSL "$base/$file" -o "$tmp/$file" || fail "could not download $base/$file"
curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt" || fail "could not download the checksums"

want="$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/checksums.txt")"
if command -v sha256sum >/dev/null 2>&1; then
	got="$(sha256sum "$tmp/$file" | awk '{ print $1 }')"
else
	got="$(shasum -a 256 "$tmp/$file" | awk '{ print $1 }')"
fi
[ -n "$want" ] && [ "$want" = "$got" ] || fail "checksum does not match, nothing was installed"

tar -xzf "$tmp/$file" -C "$tmp" glossa
mkdir -p "$dir"
mv "$tmp/glossa" "$dir/glossa"
chmod 755 "$dir/glossa"

echo "Installed $("$dir/glossa" version) to $dir/glossa"
case ":$PATH:" in
*":$dir:"*) echo "Run: glossa" ;;
*) echo "Add $dir to your PATH, then run: glossa" ;;
esac
