#!/bin/sh
# Installs ras: downloads the build for this machine, checks it against
# the published SHA256SUMS, and puts it on the PATH. Nothing else changes.
#
#   curl -fsSL https://ras.devcat.site/install.sh | sh
#
# RAS_INSTALL_DIR picks the folder (default /usr/local/bin when writable,
# else ~/.local/bin). The checksum comes from the same place as the build,
# so it catches a broken download, not a tampered server.
set -eu

base="${RAS_DOWNLOAD:-https://ras.devcat.site/dl}"
case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) echo "ras: there is no build for $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) echo "ras: there is no build for $(uname -m)" >&2; exit 1 ;;
esac
file="ras-$os-$arch"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fetch() {
	if command -v curl >/dev/null 2>&1; then curl -fsSL --retry 3 "$1" -o "$2"; else wget -q -O "$2" "$1"; fi
}
fetch "$base/$file" "$tmp/ras"
fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS"
want=$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/SHA256SUMS")
have=$( (sha256sum "$tmp/ras" 2>/dev/null || shasum -a 256 "$tmp/ras") | cut -d' ' -f1)
if [ -z "$want" ] || [ "$want" != "$have" ]; then
	echo "ras: the download doesn't match its checksum, so nothing was installed" >&2
	exit 1
fi
chmod 755 "$tmp/ras"

dir="${RAS_INSTALL_DIR:-}"
if [ -z "$dir" ]; then
	if [ -w /usr/local/bin ]; then dir=/usr/local/bin; else dir="$HOME/.local/bin"; fi
fi
mkdir -p "$dir"
mv "$tmp/ras" "$dir/ras"
echo "ras is installed at $dir/ras"
case ":$PATH:" in
*":$dir:"*) ;;
*) echo "Add it to your PATH: export PATH=\"$dir:\$PATH\"" ;;
esac
echo "Try it on a repository, which RAS only reads: ras plan -dir /path/to/a/repository"
