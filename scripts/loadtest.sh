#!/usr/bin/env bash
#
# Load test the global feed endpoint with `hey` and print QPS + latency
# percentiles. The feed is the read-heavy hot path this project optimises
# (cursor pagination + Redis-backed counts), so it is the right target for a
# baseline that Project 4 will later tune.
#
# Prerequisites:
#   - The stack is running (e.g. `docker compose up`) and reachable at $BASE_URL.
#   - `hey` is installed:  go install github.com/rakyll/hey@latest
#   - Some content exists. Run with SEED=1 once to create a user + 200 posts.
#
# Usage:
#   SEED=1 ./scripts/loadtest.sh          # seed data, then load test
#   ./scripts/loadtest.sh                 # load test only
#   BASE_URL=http://host:8080 N=20000 C=100 ./scripts/loadtest.sh

set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:8080}"
API="$BASE_URL/api/v1"
N="${N:-20000}"   # total requests
C="${C:-100}"     # concurrency
SEED="${SEED:-0}"

command -v hey >/dev/null 2>&1 || {
  echo "error: 'hey' not found. Install with: go install github.com/rakyll/hey@latest" >&2
  exit 1
}

if [[ "$SEED" == "1" ]]; then
  echo ">> Seeding a user and 200 posts..."
  TS=$(date +%s)
  USER="loadtester_${TS}"
  curl -s -X POST "$API/auth/register" \
    -H 'Content-Type: application/json' \
    -d "{\"username\":\"$USER\",\"email\":\"$USER@example.com\",\"password\":\"password1\"}" >/dev/null || true

  TOKEN=$(curl -s -X POST "$API/auth/login" \
    -H 'Content-Type: application/json' \
    -d "{\"account\":\"$USER\",\"password\":\"password1\"}" \
    | sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p')

  for i in $(seq 1 200); do
    curl -s -X POST "$API/posts" \
      -H 'Content-Type: application/json' \
      -H "Authorization: Bearer $TOKEN" \
      -d "{\"title\":\"post $i\",\"content\":\"body of post $i\",\"tags\":[\"load\"]}" >/dev/null
  done
  echo ">> Seed complete."
fi

echo ">> Load testing GET $API/posts?limit=20  (N=$N, C=$C)"
hey -n "$N" -c "$C" "$API/posts?limit=20"
