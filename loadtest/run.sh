#!/bin/sh
# Runs one load test: `make load-spike SHOPPERS=500`, `make load-sale`,
# `make load-cancel`, `make load-limits` or `make demo-failure`. It needs only Docker.
set -eu
cd "$(dirname "$0")/.."
scenario=$1
script=$scenario check=check
[ "$scenario" != cancel ] || check=cancel
# COMPOSE comes from the Makefile.
compose="$COMPOSE -f deploy/compose.load.yaml"
results=loadtest/results/$scenario
mkdir -p "$results"
rm -f "$results/shoppers.jsonl" "$results/summary.json" "$results/timeline.jsonl"
if [ "$scenario" = failure ]; then
    # The same crowd as in `sale`, but let in slowly, so the sale lasts until
    # everything was broken once. More people would only wait longer.
    script=sale check=failure SHOPPERS=${SHOPPERS:-400}
    compose="$compose -f deploy/compose.failure.yaml"
    # The real configuration with a switch to refuse webhooks.
    sed 's|location /webhooks/ {|& if (-f /tmp/webhooks-blocked) { return 503; }|' deploy/nginx/default.conf >"$results/nginx.conf"
    grep -q webhooks-blocked "$results/nginx.conf"
fi
SHOPPERS=${SHOPPERS:-1000}

COMMIT=$(git rev-parse --short HEAD)
git diff --quiet HEAD || COMMIT="$COMMIT with changes"
MACHINE="$(docker info --format '{{.OperatingSystem}}, {{.Architecture}}, {{.NCPU}} CPUs') and $(docker info --format '{{.MemTotal}}' | awk '{printf "%.0f GB", $1 / 1024 ^ 3}') for Docker"
export COMMIT MACHINE SCENARIO="$scenario"
# With OBSERVE=1, a twentieth of the requests is enough to look at.
export TRACE_RATIO="${TRACE_RATIO:-0.05}"

if [ "$scenario" = limits ]; then
    # The normal limits, and no declined cards that would need a second try.
    export IP_LIMIT_PER_MINUTE="" SIGN_IN_LIMIT_PER_MINUTE="" FAKEPAY_DECLINE_RATE=0
fi

echo "Starting SeatGate with its own database for load tests"
$compose up --build --detach --wait --remove-orphans --quiet-pull web worker redis mailpit fakepay ${OBSERVERS:-}
# If the api containers were just replaced, nginx can know none of them for some
# seconds, and that would count as server errors. Starting again, it asks at once.
$compose restart web
$compose exec -T web sh -c 'until wget -q -O /dev/null http://127.0.0.1/api/events; do sleep 1; done'
$compose build --quiet loadtest
event=$($compose run --rm --no-deps -T loadtest event "$scenario")

if [ "$scenario" = limits ]; then
    trap '{ $compose unpause postgres; $compose start redis; } >/dev/null 2>&1 || true' EXIT
    step() {
        $compose run --rm --no-deps -T --user "$(id -u):$(id -g)" -e STEP="$1" -e EVENT_ID="$event" k6 run --quiet /scripts/limits.js
    }
    echo "A few people go far too fast. This takes about a minute."
    step fast
    $compose pause postgres
    step full
    $compose unpause postgres
    step after
    $compose stop redis
    step without-redis
    echo "The limits hold."
    exit
fi

# The live seat maps that the shoppers have open. k6 can't read them itself.
EVENT_ID="$event" $compose up --detach --wait --no-deps pages
trap '$compose rm --stop --force pages >/dev/null 2>&1' EXIT

if [ "$scenario" = failure ]; then
    EVENT_ID="$event" $compose up --detach --wait --no-deps --force-recreate watch
    compose="$compose" sh loadtest/break.sh "$event" &
    breaking=$!
    # Whatever happens, also Ctrl-C, leave a system that works.
    trap 'exit 1' INT TERM
    trap '{ kill $breaking; $compose rm --stop --force pages watch; $compose exec -T web rm -f /tmp/webhooks-blocked
        $compose start api worker redis; } >/dev/null 2>&1 || true' EXIT
    echo "$SHOPPERS shoppers want 500 seats, and four things break. This takes about 6 minutes."
else
    echo "$SHOPPERS shoppers want 500 seats. This takes 2 to 4 minutes."
fi
# As the current user, so the files in results/ belong to you.
$compose run --rm --no-deps -T --user "$(id -u):$(id -g)" -e SHOPPERS="$SHOPPERS" -e EVENT_ID="$event" -e SCENARIO="$scenario" \
    k6 run --quiet --log-format raw --console-output /results/shoppers.jsonl "/scripts/$script.js"
if [ "$scenario" = failure ]; then
    wait "$breaking" || { echo "loadtest/break.sh failed" >&2; exit 1; }
    # Without stderr, where the Redis library complains while Redis is gone.
    docker logs "$($compose ps --quiet watch)" 2>/dev/null >"$results/timeline.jsonl"
fi
$compose run --rm --no-deps -T loadtest "$check" "$event" "$SHOPPERS" /results
