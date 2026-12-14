#!/usr/bin/env bash
# Every any-skills config under examples/ must pass `config validate`, and the
# any-rag config of with-any-rag must pass `any-rag config validate`
# (any-rag on PATH; mise pins it).
# Usage: scripts/check-examples.sh <any-skills binary>
set -euo pipefail
bin=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
cd "$(git rev-parse --show-toplevel)/examples"
HOME=$(mktemp -d)
# The ui role with OIDC needs a session key of 32 characters at validate time.
ANY_SKILLS_UI_SESSION_KEY=$(printf "x%.0s" {1..32})
export HOME ANY_SKILLS_UI_SESSION_KEY
while IFS= read -r f; do
  echo "== $f" >&2
  (cd "$(dirname "$f")" && "$bin" config validate --config "$(basename "$f")")
done < <(find . -name '*.yaml' ! -name compose.yaml ! -name any-rag.yaml | sort)
echo "== with-any-rag/any-rag.yaml" >&2
any-rag config validate --config with-any-rag/any-rag.yaml
