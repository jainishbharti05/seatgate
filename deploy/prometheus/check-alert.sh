#!/bin/sh
# Checks observability on the running system: `make up OBSERVE=1 check-alert`.
# One hold must be one trace with its SQL. Then it stops the worker while people
# wait, and the alert QueueStuck must fire, and end after the worker is back. It
# takes about 4 minutes and removes everything that it creates.
set -eu
web=http://localhost:8080
new_id() { cat /proc/sys/kernel/random/uuid 2>/dev/null || uuidgen | tr 'A-F' 'a-f'; }
event=$(new_id)
mailbox=http://localhost:8025
mail="alert-check-$event.example.com"
cookies=$(mktemp -d)

sql() { $COMPOSE exec -T postgres psql -U seatgate -d seatgate -v ON_ERROR_STOP=1 -qAt; }

clean_up() {
    $COMPOSE start worker >/dev/null 2>&1 || true
    rm -r "$cookies"
    sql <<SQL || true
DELETE FROM seat_claims USING holds h WHERE h.id = hold_id AND h.event_id = '$event';
DELETE FROM holds WHERE event_id = '$event';
DELETE FROM seats WHERE event_id = '$event';
DELETE FROM sections WHERE event_id = '$event';
DELETE FROM events WHERE id = '$event';
DELETE FROM idempotency_keys USING users u WHERE u.id = user_id AND u.email LIKE '%@$mail';
DELETE FROM sign_in_codes WHERE email LIKE '%@$mail';
DELETE FROM users WHERE email LIKE '%@$mail';
SQL
}
trap clean_up EXIT
trap 'exit 1' INT TERM

# until_true SECONDS WHAT COMMAND... runs the command until it succeeds.
until_true() {
    left=$1 what=$2
    shift 2
    until "$@"; do
        left=$((left - 2))
        if [ "$left" -le 0 ]; then
            echo "FAILED: $what"
            exit 1
        fi
        sleep 2
    done
    echo "ok: $what"
}

seat=$(sql <<SQL
WITH title AS (
    INSERT INTO titles (name, category) VALUES ('Alert check $event', 'concert') RETURNING id
), venue AS (
    INSERT INTO venues (name, city) VALUES ('Nowhere $event', 'Nowhere') RETURNING id
)
INSERT INTO events (id, title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
SELECT '$event', title.id, venue.id, now() + interval '1 hour', now(), now(), 1 FROM title, venue;
INSERT INTO sections (event_id, name, price_cents, position) VALUES ('$event', 'Floor', 5000, 1);
INSERT INTO seats (event_id, section_id, row_label, seat_number)
SELECT event_id, id, 'A', n FROM sections, generate_series(1, 5) n WHERE event_id = '$event';
SELECT min(id) FROM seats WHERE event_id = '$event';
SQL
)

# The code is the first thing in the subject of the email.
code_arrived() {
    code=$(curl -fsSG "$mailbox/api/v1/search" --data-urlencode "query=to:\"$1@$mail\"" | sed -n 's/.*"Subject":"\([0-9]\{6\}\) .*/\1/p')
    test -n "$code"
}

sign_in() {
    id=$(new_id)
    curl -fsS -H 'Content-Type: application/json' -d "{\"id\":\"$id\",\"email\":\"$1@$mail\"}" "$web/api/session/code"
    until_true 30 "the code for person $1 arrives" code_arrived "$1"
    curl -fsS -o /dev/null -c "$cookies/$1" -H 'Content-Type: application/json' -d "{\"id\":\"$id\",\"code\":\"$code\"}" "$web/api/session"
}

# The event lets in one person a minute, so the first gets in and the others wait.
for n in 1 2 3 4 5; do
    sign_in "$n"
    curl -fsS -o "$cookies/place-$n" -b "$cookies/$n" -X POST "$web/api/events/$event/queue"
done
token=$(sed -n 's/.*"admission_token":"\([^"]*\)".*/\1/p' "$cookies/place-1")
request=$(curl -fsS -o /dev/null -D - -b "$cookies/1" -H "X-Admission-Token: $token" -H "Idempotency-Key: $event" \
    -H 'Content-Type: application/json' -d "{\"seat_ids\":[$seat]}" "$web/api/events/$event/holds" |
    tr -d '\r' | sed -n 's/^[Xx]-[Rr]equest-[Ii]d: //p')

# The log line of the request has the id of its trace.
trace_arrived() {
    trace=$($COMPOSE logs --no-log-prefix api | grep "$request" | sed -n 's/.*"trace_id":"\([0-9a-f]*\)".*/\1/p' | head -n 1)
    test -n "$trace" && curl -fsS -o "$cookies/trace" "http://localhost:16686/api/v3/traces/$trace" 2>/dev/null &&
        grep -q '"name":"InsertSeatClaims"' "$cookies/trace"
}
until_true 30 "the hold is one trace with its SQL" trace_arrived
echo "    http://localhost:16686/trace/$trace"
echo "    $(grep -o '"name":"[^"]*","kind"' "$cookies/trace" | cut -d'"' -f4 | sort -u | paste -s -d , - | sed 's/,/, /g')"

alert_fires() {
    curl -fsSG http://localhost:9090/api/v1/query \
        --data-urlencode "query=ALERTS{alertname=\"QueueStuck\",alertstate=\"firing\",event_id=\"$event\"}" | grep -q '"value"'
}
alert_ended() { ! alert_fires; }
alert_ended
$COMPOSE stop worker 2>/dev/null
echo "The worker is stopped. The alert should come after about 2 minutes."
until_true 240 "the alert QueueStuck fires" alert_fires
$COMPOSE start worker 2>/dev/null
until_true 90 "the alert ends after the worker is back" alert_ended
