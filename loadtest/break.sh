#!/bin/sh
# Breaks four things during a sale, one after the other: `make demo-failure`.
# run.sh starts this next to k6. The marks tell the program `watch` when
# something happens, and api/cmd/loadtest/failure.go looks for the same names.
set -eu
event=$1

now=0
at() { # at SECONDS WHAT: waits until so long after the sale has opened
    sleep "$(($1 - now))"
    now=$1
    echo "$(printf '%d:%02d' $(($1 / 60)) $(($1 % 60))) into the sale: $2"
}
mark() { $compose exec -T web wget -q -O /dev/null --post-data= "http://watch:9100/marks/$1"; }

lobby=$($compose exec -T postgres psql -U seatgate -d seatgate -qAt \
    -c "SELECT greatest(0, ceil(extract(epoch FROM sale_starts_at - now())))::int FROM events WHERE id = '$event'")
sleep "$lobby"

# kill sends SIGKILL, so nothing can finish what it was doing.
api=$($compose ps --quiet api | head -n 1)
at 15 "one of two api instances is killed"
docker kill "$api" >/dev/null
mark api-broken
at 35 "it is started again"
docker start "$api" >/dev/null
mark api-repaired

at 45 "nginx refuses all webhooks for a minute"
$compose exec -T web touch /tmp/webhooks-blocked
mark webhooks-broken
at 105 "webhooks get through again"
mark webhooks-repaired
$compose exec -T web rm /tmp/webhooks-blocked

at 120 "the worker is killed while people pay"
$compose kill worker >/dev/null 2>&1
mark worker-broken
at 140 "it is started again"
mark worker-repaired
$compose start worker >/dev/null 2>&1

at 160 "Redis is killed and started again"
$compose kill redis >/dev/null 2>&1
mark redis-broken
$compose start redis >/dev/null 2>&1
mark redis-repaired
echo "Nothing else breaks. The rest of the line is let in now."
