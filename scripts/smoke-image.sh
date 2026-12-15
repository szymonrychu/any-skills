#!/usr/bin/env bash
# Container smoke test: run the image, wait for /readyz, ask the API who the
# local principal is, then create a category and a skill, publish it and read
# it back. Usage: scripts/smoke-image.sh IMAGE
set -euo pipefail

image=${1:?usage: smoke-image.sh IMAGE}
port=${PORT:-18080}
name=any-skills-smoke-$$
trap 'docker logs "$name" 2>&1 | tail -n 40 || true; docker rm -f "$name" >/dev/null 2>&1 || true' EXIT

# The image refuses a non-loopback bind without auth unless told otherwise;
# the published port is bound to the host loopback only.
docker run -d --name "$name" -p "127.0.0.1:$port:8080" "$image" serve --listen 0.0.0.0:8080 --insecure >/dev/null

base=http://127.0.0.1:$port
for _ in $(seq 1 60); do
  curl -fsS "$base/readyz" >/dev/null 2>&1 && break
  sleep 1
done
curl -fsS "$base/readyz" >/dev/null

curl -fsS "$base/api/v1/whoami" | grep -q '"subject"' || { echo "whoami did not answer with a subject" >&2; exit 1; }

api=$base/api/v1
json='Content-Type: application/json'
curl -fsS -X POST -H "$json" -d '{"name":"smoke"}' "$api/categories" | grep -q '"name":"smoke"' || { echo "category was not created" >&2; exit 1; }
curl -fsS -X PUT -H "$json" -d '{"description":"A smoke test skill","category":"smoke","markdown":"# Smoke\n\nIt works.\n"}' "$api/skills/smoke-skill" | grep -q '"version":1' || { echo "skill was not published" >&2; exit 1; }
curl -fsS "$api/skills/smoke-skill" | grep -q 'It works' || { echo "published skill was not read back" >&2; exit 1; }
curl -fsS "$api/skills?category=smoke" | grep -q '"smoke-skill"' || { echo "skill is not listed" >&2; exit 1; }
echo "smoke ok: $image"
