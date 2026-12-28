#!/bin/sh
# Runs one load test: `make load-spike SHOPPERS=500` or
# `make load-sale`. It needs only Docker.
set -eu
cd "$(dirname "$0")/.."
scenario=$1
SHOPPERS=${SHOPPERS:-1000}
# COMPOSE comes from the Makefile.
compose="$COMPOSE -f deploy/compose.load.yaml"
results=loadtest/results/$scenario
mkdir -p "$results"
rm -f "$results/shoppers.jsonl" "$results/summary.json"

COMMIT=$(git rev-parse --short HEAD)
git diff --quiet HEAD || COMMIT="$COMMIT with changes"
MACHINE="$(docker info --format '{{.OperatingSystem}}, {{.Architecture}}, {{.NCPU}} CPUs') and $(docker info --format '{{.MemTotal}}' | awk '{printf "%.0f GB", $1 / 1024 ^ 3}') for Docker"
export COMMIT MACHINE SCENARIO="$scenario"

echo "Starting SeatGate with its own database for load tests"
$compose up --build --detach --wait --remove-orphans --quiet-pull web worker redis fakepay
# If the api containers were just replaced, nginx can know none of them for some
# seconds, and that would count as server errors. Starting again, it asks at once.
$compose restart web
$compose exec -T web sh -c 'until wget -q -O /dev/null http://127.0.0.1/api/events; do sleep 1; done'
$compose build --quiet loadtest
event=$($compose run --rm --no-deps -T loadtest event "$scenario")
# The live seat maps that the shoppers have open. k6 can't read them itself.
EVENT_ID="$event" $compose up --detach --wait --no-deps pages
trap '$compose rm --stop --force pages >/dev/null 2>&1' EXIT

echo "$SHOPPERS shoppers want 500 seats. This takes 2 to 4 minutes."
# As the current user, so the files in results/ belong to you.
$compose run --rm --no-deps -T --user "$(id -u):$(id -g)" -e SHOPPERS="$SHOPPERS" -e EVENT_ID="$event" \
    k6 run --quiet --log-format raw --console-output /results/shoppers.jsonl "/scripts/$scenario.js"
$compose run --rm --no-deps -T loadtest check "$event" "$SHOPPERS" /results
