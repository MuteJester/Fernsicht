#!/bin/sh
# Render the Homebrew formula and Scoop manifest for a release.
#
#   render.sh DIST_DIR VERSION TAG
#
# Reads DIST_DIR/SHA256SUMS and writes DIST_DIR/fernsicht.rb and
# DIST_DIR/fernsicht.json. Used by cli-release.yml and by the CI
# template check, so what CI checks is what a release ships.
set -eu
dist="$1"; version="$2"; tag="$3"
here="$(cd "$(dirname "$0")" && pwd)"

sha_of() {
  s="$(grep " $1\$" "$dist/SHA256SUMS" | awk '{print $1}')"
  if [ -z "$s" ]; then
    echo "render.sh: no SHA256SUMS entry for $1" >&2
    exit 1
  fi
  printf '%s' "$s"
}
SHA_DARWIN_AMD64="$(sha_of fernsicht-darwin-amd64)"
SHA_DARWIN_ARM64="$(sha_of fernsicht-darwin-arm64)"
SHA_LINUX_AMD64="$(sha_of fernsicht-linux-amd64)"
SHA_LINUX_ARM64="$(sha_of fernsicht-linux-arm64)"
SHA_WINDOWS_AMD64="$(sha_of fernsicht-windows-amd64.exe)"
SHA_WINDOWS_ARM64="$(sha_of fernsicht-windows-arm64.exe)"

for tmpl in "$here/fernsicht.rb.tmpl" "$here/fernsicht.json.tmpl"; do
  out="$dist/$(basename "${tmpl%.tmpl}")"
  sed \
    -e "s|__VERSION__|$version|g" \
    -e "s|__TAG__|$tag|g" \
    -e "s|__SHA_DARWIN_AMD64__|$SHA_DARWIN_AMD64|g" \
    -e "s|__SHA_DARWIN_ARM64__|$SHA_DARWIN_ARM64|g" \
    -e "s|__SHA_LINUX_AMD64__|$SHA_LINUX_AMD64|g" \
    -e "s|__SHA_LINUX_ARM64__|$SHA_LINUX_ARM64|g" \
    -e "s|__SHA_WINDOWS_AMD64__|$SHA_WINDOWS_AMD64|g" \
    -e "s|__SHA_WINDOWS_ARM64__|$SHA_WINDOWS_ARM64|g" \
    "$tmpl" > "$out"
  echo "→ $out"
done
