#!/bin/sh
# Installs proton-filter from a GitHub release.
#
#   curl -fsSL https://raw.githubusercontent.com/johnforeland/proton-filter-cli/main/scripts/install.sh | sh
#
# Options (or the environment variables):
#   --version <x.y.z>      PROTON_FILTER_VERSION      install this release, not the newest
#   --install-dir <dir>    PROTON_FILTER_INSTALL_DIR  default: ~/.local/bin
#   PROTON_FILTER_VERIFY=1  also check the checksums file's signature with
#                           'gh attestation verify' (needs gh; releases from
#                           after it was added)
set -eu

repo=johnforeland/proton-filter-cli
version=${PROTON_FILTER_VERSION:-}
dir=${PROTON_FILTER_INSTALL_DIR:-$HOME/.local/bin}

while [ $# -gt 0 ]; do
  case $1 in
    --version) version=${2:?--version needs a value}; shift 2 ;;
    --install-dir) dir=${2:?--install-dir needs a value}; shift 2 ;;
    *) echo "error: unknown option $1" >&2; exit 1 ;;
  esac
done
version=${version#v}

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "error: $(uname -s) is not supported; builds exist for macOS and Linux" >&2; exit 1 ;;
esac
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) echo "error: $(uname -m) is not supported; builds exist for amd64 and arm64" >&2; exit 1 ;;
esac

fetch() { # url, output file
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --proto '=https' --tlsv1.2 -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q --https-only -O "$2" "$1"
  else
    echo "error: curl or wget is needed" >&2
    exit 1
  fi
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$1" | sed 's/.*= //'
  else
    echo "error: sha256sum, shasum or openssl is needed to check the download" >&2
    exit 1
  fi
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

if [ -z "$version" ]; then
  fetch "https://api.github.com/repos/$repo/releases/latest" "$tmp/latest.json"
  version=$(sed -n 's/.*"tag_name": *"v\{0,1\}\([^"]*\)".*/\1/p' "$tmp/latest.json" | head -n 1)
  [ -n "$version" ] || { echo "error: no release found" >&2; exit 1; }
fi

name=proton-filter-cli_${version}_${os}_${arch}.tar.gz
base=https://github.com/$repo/releases/download/v$version
echo "Installing proton-filter $version ($os/$arch)"
fetch "$base/$name" "$tmp/$name"
fetch "$base/proton-filter-cli_${version}_checksums.txt" "$tmp/checksums.txt"

if [ "${PROTON_FILTER_VERIFY:-}" = 1 ]; then
  command -v gh >/dev/null 2>&1 || { echo "error: PROTON_FILTER_VERIFY needs gh" >&2; exit 1; }
  gh attestation verify "$tmp/checksums.txt" --repo "$repo" >/dev/null ||
    { echo "error: the checksums file has no valid signature from $repo" >&2; exit 1; }
fi

want=$(awk -v n="$name" '$2 == n { print $1 }' "$tmp/checksums.txt")
[ -n "$want" ] || { echo "error: no checksum for $name" >&2; exit 1; }
[ "$(sha256 "$tmp/$name")" = "$want" ] || { echo "error: the download doesn't match its checksum" >&2; exit 1; }

tar -xzf "$tmp/$name" -C "$tmp" proton-filter
mkdir -p "$dir"
install -m 755 "$tmp/proton-filter" "$dir/proton-filter"
"$dir/proton-filter" --help >/dev/null

echo "Installed $dir/proton-filter"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "Add it to your PATH: export PATH=\"$dir:\$PATH\"" ;;
esac
echo
echo "Next:"
echo "  proton-filter init"
echo "  proton-filter login"
