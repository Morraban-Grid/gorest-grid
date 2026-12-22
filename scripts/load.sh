#!/bin/sh
# Runs both load scenarios, each on a new database, and removes the stack.
set -eu
cd "$(dirname "$0")/.."
export GOREST_PORT=18083 GOREST_DB_PORT=15434 GOREST_DB_PASSWORD=gorest-dev GOREST_API_KEYS= GOREST_LOG_LEVEL=warn
project=gorest-load
dc() { docker compose -p "$project" "$@"; }
trap 'dc down -v >/dev/null 2>&1' EXIT
failed=0
for scenario in holds reads; do
	dc down -v >/dev/null 2>&1
	dc up --build -d --wait >/dev/null 2>&1
	echo "=== $scenario"
	docker run --rm -i --network "${project}_default" \
		-e BASE_URL=http://api:8080 -e SCENARIO="$scenario" -e DURATION="${DURATION:-60s}" \
		grafana/k6:2.4.0 run --quiet - <load/load.js || failed=1
done
exit "$failed"
