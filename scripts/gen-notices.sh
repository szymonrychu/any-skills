#!/usr/bin/env bash
# Generates THIRD_PARTY_NOTICES/ for the release zips: the license text of every
# Go module linked into the binary (go-licenses). Usage: scripts/gen-notices.sh [OUTDIR]
set -euo pipefail
cd "$(dirname "$0")/.."
out=${1:-THIRD_PARTY_NOTICES}
rm -rf "$out"
# Dependencies differ per platform, so collect every GOOS goreleaser builds and merge
# them; go-licenses save needs a fresh dir per run.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$out"
for goos in linux darwin windows; do
  GOOS=$goos go-licenses save ./cmd/... --ignore github.com/segmentio/asm --save_path="$tmp/$goos"
  (cd "$tmp/$goos" && find . -type f) | while read -r f; do [ -e "$out/$f" ] || { mkdir -p "$out/$(dirname "$f")" && cp "$tmp/$goos/$f" "$out/$f"; }; done
done
test -n "$(find "$out" -type f -name 'LICENSE*' | head -n 1)" || { echo "no Go module licenses generated" >&2; exit 1; }
mkdir -p "$out/fonts"
cp internal/web/static/fonts/google-sans-flex.LICENSE internal/web/static/fonts/google-sans-code.LICENSE "$out/fonts/"
mkdir -p "$out/web"
cp internal/web/static/*.LICENSE "$out/web/"
printf 'Third-party notices for any-skills.\n\nEach directory holds the license texts of a Go module linked into the binary.\nfonts/ holds the licenses of the Google Sans Flex and Google Sans Code fonts served by the web UI.\nweb/ holds the licenses of the JavaScript libraries vendored into the web UI.\n' >"$out/README.txt"
