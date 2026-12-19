#!/usr/bin/env bash
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
css=internal/web/static/app.css
fail=0

hex=$(awk '
  /^[[:space:]]*:root(\[[^]]*\])?[[:space:]]*\{/ { root = 1; next }
  root && /^[[:space:]]*\}/ { root = 0; next }
  !root && /#[0-9a-fA-F]{3,8}([^0-9a-zA-Z_-]|$)/ { printf "%d: %s\n", NR, $0 }
' "$css")
if [ -n "$hex" ]; then
  echo "design: hex colour outside a :root block in $css:" >&2
  echo "$hex" >&2
  fail=1
fi

px=$(grep -nE 'font-size:[[:space:]]*[0-9.]+px|font:[[:space:]]*[0-9.]+px' "$css" || true)
if [ -n "$px" ]; then
  echo "design: font size in px in $css:" >&2
  echo "$px" >&2
  fail=1
fi

[ "$fail" = 0 ] && echo "design ok"
exit "$fail"
