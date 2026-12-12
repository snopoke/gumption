#!/usr/bin/env bash
# The e2e web server (playwright.config.ts -> webServer): starts throwaway
# PostgreSQL and ClickHouse containers on free ports, applies the migrations
# with `gumption migrate`, and runs `gumption serve` on 127.0.0.1:<port>
# against them. Every run starts from empty databases, so the smoke tests
# see a new install (sign-up open). The containers are removed when this
# script exits or is stopped, and before a run starts.
#
# Usage: e2e/serve.sh <port>. Needs Docker. Override the images with
# GUMPTION_E2E_POSTGRES_IMAGE and GUMPTION_E2E_CLICKHOUSE_IMAGE (for example
# to pull from a mirror).
set -euo pipefail

port="$1"
here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/../.." && pwd)"
bin="$repo/bin/gumption"
name="gumption-e2e-$port"
pg_image="${GUMPTION_E2E_POSTGRES_IMAGE:-postgres:18-alpine}"
ch_image="${GUMPTION_E2E_CLICKHOUSE_IMAGE:-clickhouse/clickhouse-server:25.8}"

cleanup() {
  if [[ -n "${serve_pid:-}" ]]; then kill "$serve_pid" 2>/dev/null || true; fi
  docker rm -f "$name-pg" "$name-ch" >/dev/null 2>&1 || true
}
cleanup
trap cleanup EXIT
trap 'exit 143' TERM INT

docker run -d --rm --name "$name-pg" \
  -e POSTGRES_USER=gumption -e POSTGRES_PASSWORD=gumption -e POSTGRES_DB=gumption \
  -p 127.0.0.1::5432 "$pg_image" >/dev/null
docker run -d --rm --name "$name-ch" \
  -e CLICKHOUSE_USER=gumption -e CLICKHOUSE_PASSWORD=gumption -e CLICKHOUSE_DB=gumption \
  -e CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT=1 \
  -v "$repo/deploy/clickhouse/low-memory.xml:/etc/clickhouse-server/config.d/low-memory.xml:ro" \
  -v "$repo/deploy/clickhouse/low-memory-users.xml:/etc/clickhouse-server/users.d/low-memory-users.xml:ro" \
  -p 127.0.0.1::9000 "$ch_image" >/dev/null

host_port() { docker port "$1" "$2/tcp" | head -n 1 | sed 's/.*://'; }
export GUMPTION_POSTGRES_DSN="postgres://gumption:gumption@127.0.0.1:$(host_port "$name-pg" 5432)/gumption?sslmode=disable"
export GUMPTION_CLICKHOUSE_DSN="clickhouse://gumption:gumption@127.0.0.1:$(host_port "$name-ch" 9000)/gumption"

# The databases take a few seconds to accept connections.
for _ in $(seq 1 90); do
  if "$bin" migrate >/dev/null 2>&1; then break; fi
  sleep 1
done
"$bin" migrate

"$bin" serve --listen "127.0.0.1:$port" &
serve_pid=$!
wait "$serve_pid"
