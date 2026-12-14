#!/usr/bin/env bash
# Chart check: exactly one chart, lint and template pass for the default and the
# Postgres+Ingress values, the chart renders no Secret object, and the guards
# refuse unsafe combinations. Needs helm only (no cluster).
set -euo pipefail

chart=charts/any-skills
pg=$chart/ci/postgres-ingress-values.yaml
base="--set insecure=true"

n=$(git ls-files | grep -Ec '(^|/)Chart\.yaml$' || true)
[ "$n" = 1 ] || { echo "want exactly one chart, found $n" >&2; exit 1; }

for args in "" "-f $pg"; do
  # shellcheck disable=SC2086
  helm lint --strict $chart $args
  # shellcheck disable=SC2086
  out=$(helm template rel $chart $args)
  if grep -q '^kind: Secret$' <<<"$out"; then
    echo "chart renders a Secret; secrets are referenced by name only" >&2
    exit 1
  fi
done

out=$(helm template rel $chart -f $pg)
grep -q '^kind: Ingress$' <<<"$out" || { echo "ingress values rendered no Ingress" >&2; exit 1; }
grep -q 'secretKeyRef' <<<"$out" || { echo "postgres values reference no Secret" >&2; exit 1; }
grep -q 'path: /readyz' <<<"$out" || { echo "readiness probe missing" >&2; exit 1; }
grep -q 'imagePullSecrets:' <<<"$out" || { echo "imagePullSecrets values rendered no imagePullSecrets" >&2; exit 1; }
grep -q 'enableServiceLinks: false' <<<"$out" || { echo "pod spec must set enableServiceLinks: false" >&2; exit 1; }
grep -q 'name: migrate' <<<"$out" || { echo "postgres values rendered no migrate initContainer" >&2; exit 1; }
out=$(helm template rel $chart)
! grep -q 'name: migrate' <<<"$out" || { echo "sqlite values rendered a migrate initContainer" >&2; exit 1; }

must_fail() {
  if helm template rel $chart $base "$@" >/dev/null 2>&1; then
    echo "expected failure: $*" >&2
    exit 1
  fi
}
must_fail --set ingress.enabled=true
must_fail --set database.driver=postgres
must_fail --set replicaCount=2
must_fail --set unknown=1
# import.agent_repos: the schema and the program accept the same entries.
for bad in 'owner/.' 'owner/..' 'Owner/name' 'owner/' 'a/b/c' '*/x'; do
  must_fail --set "config.import.agent_repos={$bad}"
done
for good in 'owner/name' 'owner/*' '*' 'owner/.github' 'owner/..x'; do
  helm template rel $chart $base --set "config.import.agent_repos={$good}" >/dev/null 2>&1 || { echo "expected success: agent_repos $good" >&2; exit 1; }
done
must_fail --set "config.auth.agent_clients.x=agents (reviewer)"
must_fail --set config.server.instructions_limit=511
echo "chart ok"
