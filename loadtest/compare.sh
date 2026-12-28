#!/bin/sh
# Compares Postgres holds with Redis locks: `make load-compare SHOPPERS=2000`.
# It needs only Docker and takes about 20 minutes. docs/adr/0010 has the design.
set -eu
cd "$(dirname "$0")/.."
SHOPPERS=${SHOPPERS:-1000}

if [ -n "$(docker compose -p seatgate ps --quiet)" ]; then
    echo "SeatGate is running and would slow this down. Stop it with \`make down\` first." >&2
    exit 1
fi

# A project of its own, so removing its volumes can't touch other data.
compose="docker compose -p seatgate-compare -f deploy/compose.yaml -f deploy/compose.load.yaml -f deploy/compose.compare.yaml"
results=loadtest/results/compare
rm -rf "$results"
trap '$compose --profile load down --volumes --remove-orphans >/dev/null 2>&1' EXIT

COMMIT=$(git rev-parse --short HEAD)
git diff --quiet HEAD || COMMIT="$COMMIT with changes"
MACHINE="$(docker info --format '{{.OperatingSystem}}, {{.Architecture}}, {{.NCPU}} CPUs') and $(docker info --format '{{.MemTotal}}' | awk '{printf "%.0f GB", $1 / 1024 ^ 3}') for Docker"
# Compose mounts results/$SCENARIO, so each run gets a folder of its own.
export COMMIT MACHINE SCENARIO=compare SEAT_OWNER=postgres

run() { # one crowd: run normal|slow|restart
    export SCENARIO="compare/$SEAT_OWNER/$1"
    mkdir -p "loadtest/results/$SCENARIO"
    slow=1
    [ "$1" != normal ] || slow=0
    event=$($compose run --rm --no-deps -T loadtest event compare)
    EVENT_ID="$event" $compose up --detach --wait --no-deps --force-recreate pages
    if [ "$1" = restart ]; then
        # By then everyone has arrived and most of those with seats are paying.
        (sleep 20 && $compose restart redis) &
    fi
    $compose run --rm --no-deps -T --user "$(id -u):$(id -g)" -e SHOPPERS="$SHOPPERS" -e EVENT_ID="$event" -e SLOW_PAYMENTS="$slow" \
        k6 run --quiet --log-format raw --console-output /results/shoppers.jsonl /scripts/spike.js
    wait
    $compose run --rm --no-deps -T loadtest record "$event" "$SHOPPERS" /results >"loadtest/results/$SCENARIO/row.json"
}

$compose --profile load build --quiet
for SEAT_OWNER in postgres redis-checked redis-unchecked; do
    $compose --profile load down --volumes --remove-orphans
    $compose up --detach --wait --quiet-pull web worker redis mailpit fakepay
    $compose run --rm --no-deps -T lockbench prepare
    for trouble in normal slow restart; do
        echo "$SEAT_OWNER, $trouble: $SHOPPERS shoppers want 500 seats"
        run "$trouble"
    done
    event=$($compose run --rm --no-deps -T loadtest event compare)
    $compose run --rm --no-deps -T lockbench speed "$event" >"$results/$SEAT_OWNER/speed.json"
done
export SCENARIO=compare
$compose run --rm --no-deps -T loadtest compare "$SHOPPERS" /results
