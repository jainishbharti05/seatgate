# Data model

Postgres decides who owns a seat. Nothing in Redis is consulted when a hold is created, a booking is confirmed or a payment is captured.

The SQL on this page was run against Postgres 16.16 and compiled with sqlc 1.32.0 while planning. What was tested, and what was not, is at the end.

## Rules the schema enforces

1. A seat has at most one live claim, whatever stage that claim is at (held, paying or booked). One partial unique index covers all of them.
2. A seat is in at most one valid booking at a time. Canceled bookings stay as history. This is a second, independent constraint.
3. A user has at most one open hold per event.
4. A hold has at most one payment and at most one booking.
5. Money is a `bigint` number of cents. There are no floats.

## Titles, venues and showtimes

A title is a film, concert or other show. An event is one showtime of it at one venue. Each event has its own seats, prices, holds and queue, so nothing below the `events` table knows about titles, and the rules above work per showtime. Two halls of one venue can show the same film at the same time, so nothing forbids two events with the same title, venue and start.

Names are unique without regard to upper and lower case: titles within a category, venues within a city. Creating an event with a known name therefore adds a showtime instead of a second title. Films imported from TMDB are the exception. Two of them can share a name, so their TMDB number tells them apart. [ADR 0015](adr/0015-movies-from-tmdb.md) says how they get here and when their data is deleted.

The home page shows how full each showtime is, and that means counting all seats of all showtimes to come. Each api instance does it at most once every 10 seconds, when someone asks, and answers everyone else from memory. "Filling fast" starts at 50% sold and "Almost full" at 85%. Held seats don't count, because most holds end without a sale. The seat map itself never uses these numbers.

## Tables

```sql
-- schema
CREATE TABLE users (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email      text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_key ON users (lower(email));

CREATE TABLE titles (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text NOT NULL,
    category         text NOT NULL CHECK (category IN ('movie', 'concert', 'comedy', 'theatre', 'sport')),
    artwork          text NOT NULL DEFAULT '', -- a drawing in the web app, empty means the one of the category
    description      text NOT NULL DEFAULT '',
    languages        text[] NOT NULL DEFAULT '{}',
    duration_minutes integer CHECK (duration_minutes > 0), -- NULL means not known
    min_age          integer DEFAULT 0 CHECK (min_age BETWEEN 0 AND 21), -- 0 means everyone, NULL not known
    tmdb_id          integer, -- NULL means it isn't from TMDB
    tmdb_fetched_at  timestamptz,
    poster_key       text NOT NULL DEFAULT '', -- changes with the picture, empty means no poster
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX titles_name_key ON titles (category, lower(name)) WHERE tmdb_id IS NULL;
CREATE UNIQUE INDEX titles_tmdb_id_key ON titles (tmdb_id);

-- Apart from titles, so that reading the list doesn't read the pictures.
CREATE TABLE posters (
    title_id   uuid PRIMARY KEY REFERENCES titles (id) ON DELETE CASCADE,
    media_type text NOT NULL,
    image      bytea NOT NULL
);

CREATE TABLE venues (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL,
    city       text NOT NULL,
    address    text NOT NULL DEFAULT '',
    time_zone  text NOT NULL DEFAULT 'Asia/Kolkata', -- showtimes are shown in it
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX venues_name_key ON venues (lower(city), lower(name));

-- One showtime of a title at a venue.
CREATE TABLE events (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    title_id            uuid NOT NULL REFERENCES titles (id),
    venue_id            uuid NOT NULL REFERENCES venues (id),
    starts_at           timestamptz NOT NULL,
    lobby_opens_at      timestamptz NOT NULL,
    sale_starts_at      timestamptz NOT NULL,
    currency            text NOT NULL DEFAULT 'usd' CHECK (currency = 'usd'),
    admit_per_minute    integer NOT NULL CHECK (admit_per_minute BETWEEN 0 AND 100000),
    hold_seconds        integer NOT NULL DEFAULT 300 CHECK (hold_seconds > 0),
    payment_seconds     integer NOT NULL DEFAULT 600 CHECK (payment_seconds > 0),
    max_seats_per_hold  integer NOT NULL DEFAULT 6 CHECK (max_seats_per_hold BETWEEN 1 AND 10),
    max_seats_per_user  integer NOT NULL DEFAULT 10 CHECK (max_seats_per_user >= max_seats_per_hold),
    created_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (lobby_opens_at <= sale_starts_at AND sale_starts_at < starts_at)
);
CREATE INDEX events_title_idx ON events (title_id, starts_at);

CREATE TABLE sections (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id    uuid NOT NULL REFERENCES events (id),
    name        text NOT NULL,
    price_cents bigint NOT NULL CHECK (price_cents >= 50),
    position    integer NOT NULL,
    UNIQUE (event_id, name)
);

CREATE TABLE seats (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id    uuid NOT NULL REFERENCES events (id),
    section_id  bigint NOT NULL REFERENCES sections (id),
    row_label   text NOT NULL,
    seat_number integer NOT NULL CHECK (seat_number > 0),
    UNIQUE (section_id, row_label, seat_number)
);
CREATE INDEX seats_event_idx ON seats (event_id);

CREATE TABLE holds (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id    uuid NOT NULL REFERENCES events (id),
    user_id     uuid NOT NULL REFERENCES users (id),
    status      text NOT NULL DEFAULT 'active'
                CHECK (status IN ('active', 'paying', 'booked', 'released', 'expired')),
    total_cents bigint NOT NULL CHECK (total_cents > 0),
    expires_at  timestamptz NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    closed_at   timestamptz
);
-- Rule 3.
CREATE UNIQUE INDEX holds_one_open_per_user ON holds (event_id, user_id)
    WHERE status IN ('active', 'paying');
-- The sweeper reads only this index.
CREATE INDEX holds_expiry_idx ON holds (expires_at)
    WHERE status IN ('active', 'paying');

CREATE TABLE seat_claims (
    hold_id uuid NOT NULL REFERENCES holds (id),
    seat_id bigint NOT NULL REFERENCES seats (id),
    live    boolean NOT NULL DEFAULT true,
    PRIMARY KEY (hold_id, seat_id)
);
-- Rule 1. This is the index that prevents overselling.
CREATE UNIQUE INDEX seat_claims_one_live_per_seat ON seat_claims (seat_id) WHERE live;

CREATE TABLE payments (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    hold_id         uuid NOT NULL UNIQUE REFERENCES holds (id),
    provider_ref    text UNIQUE,
    amount_cents    bigint NOT NULL CHECK (amount_cents > 0),
    currency        text NOT NULL CHECK (currency = 'usd'),
    status          text NOT NULL DEFAULT 'creating' CHECK (status IN (
                        'creating', 'requires_payment', 'capture_pending', 'captured',
                        'cancel_pending', 'canceled', 'refund_pending', 'refunded', 'failed')),
    attempts        integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    key_version     integer NOT NULL DEFAULT 0 -- the end of the Stripe idempotency key
);
-- The payment worker reads only unfinished rows.
CREATE INDEX payments_work_idx ON payments (next_attempt_at)
    WHERE status IN ('creating', 'requires_payment', 'capture_pending', 'cancel_pending', 'refund_pending');

CREATE TABLE bookings (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    hold_id     uuid NOT NULL UNIQUE REFERENCES holds (id),
    event_id    uuid NOT NULL REFERENCES events (id),
    user_id     uuid NOT NULL REFERENCES users (id),
    status      text NOT NULL DEFAULT 'pending_capture'
                CHECK (status IN ('pending_capture', 'confirmed', 'capture_failed', 'canceled')),
    total_cents bigint NOT NULL CHECK (total_cents > 0),
    created_at  timestamptz NOT NULL DEFAULT now(),
    canceled_at timestamptz,
    CHECK ((status = 'canceled') = (canceled_at IS NOT NULL))
);
CREATE INDEX bookings_event_idx ON bookings (event_id);

-- Rule 2. The unique index is the constraint.
CREATE TABLE booking_seats (
    seat_id    bigint NOT NULL REFERENCES seats (id),
    booking_id uuid NOT NULL REFERENCES bookings (id),
    live       boolean NOT NULL DEFAULT true, -- false once the booking is canceled
    PRIMARY KEY (booking_id, seat_id)
);
CREATE UNIQUE INDEX booking_seats_one_live_per_seat ON booking_seats (seat_id) WHERE live;

CREATE TABLE idempotency_keys (
    user_id         uuid NOT NULL REFERENCES users (id),
    key             text NOT NULL CHECK (length(key) BETWEEN 8 AND 255),
    endpoint        text NOT NULL,
    request_hash    bytea NOT NULL,
    response_status integer,
    response_body   jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, key)
);
CREATE INDEX idempotency_keys_created_idx ON idempotency_keys (created_at);

CREATE TABLE webhook_events (
    event_id        text PRIMARY KEY,
    type            text NOT NULL,
    payload         jsonb NOT NULL,
    received_at     timestamptz NOT NULL DEFAULT now(),
    processed_at    timestamptz,
    attempts        integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error      text
);
CREATE INDEX webhook_events_work_idx ON webhook_events (next_attempt_at) WHERE processed_at IS NULL;
```

`seat_claims.live` is true exactly when the parent hold is `active`, `paying` or `booked`. It is a separate column because an index predicate can only look at columns of its own table. Only a transaction that has locked the parent hold may change it. A test checks that the two never drift apart.

### States

```mermaid
stateDiagram-v2
    direction LR
    [*] --> active: create hold
    active --> paying: checkout starts, expiry extended once
    active --> released: user cancels
    active --> expired: timer
    paying --> booked: card authorized
    paying --> released: user cancels
    paying --> expired: payment window ends
    booked --> released: capture fails for good
```

A booking row appears when the card is authorized, as `pending_capture`. It becomes `confirmed` only when Stripe reports the capture succeeded, and only then do we tell the user they have the seats. So a confirmed booking always means a successful payment.

## Creating a hold

One transaction at the default `READ COMMITTED` level. All steps commit together or not at all.

**Step 1. Claim the idempotency key.** If a row comes back, this is a new request. If not, read the stored row and return its response, or 422 if the hash differs. A duplicate that arrives while the first is still running waits on the primary key until the first one finishes.

```sql
-- name: ClaimIdempotencyKey :execrows
INSERT INTO idempotency_keys (user_id, key, endpoint, request_hash)
VALUES (@user_id, @key, @endpoint, @request_hash)
ON CONFLICT (user_id, key) DO NOTHING;
```

**Step 2. Reject the common case cheaply.** Most requests in a spike are for seats that are already gone. This check takes no locks and writes nothing. It is only an optimization, and correctness does not depend on it.

```sql
-- name: CountTakenSeats :one
SELECT count(*)
FROM seat_claims c
JOIN holds h ON h.id = c.hold_id
WHERE c.live
  AND c.seat_id = ANY(@seat_ids::bigint[])
  AND (h.status = 'booked' OR h.expires_at > now());
```

**Step 3. Lock the seats, in id order, without waiting.** If any seat is locked by another request, Postgres raises error 55P03 and we answer 409. If the row count is less than the number of seats asked for, a seat id was wrong and we answer 422.

```sql
-- name: LockSeats :many
SELECT s.id, sec.price_cents
FROM seats s
JOIN sections sec ON sec.id = s.section_id
WHERE s.event_id = @event_id
  AND s.id = ANY(@seat_ids::bigint[])
ORDER BY s.id
FOR NO KEY UPDATE OF s NOWAIT;
```

**Step 4. Expire stale holds that are in the way.** This covers holds on these seats and this user's own old hold. It is what makes a late sweep harmless.

```sql
-- name: ExpireStaleHoldsForRequest :one
WITH stale AS (
    SELECT h.id
    FROM holds h
    WHERE h.status IN ('active', 'paying')
      AND h.expires_at <= now()
      AND h.id IN (
          SELECT c.hold_id FROM seat_claims c
          WHERE c.live AND c.seat_id = ANY(@seat_ids::bigint[])
          UNION ALL
          SELECT o.id FROM holds o
          WHERE o.event_id = @event_id AND o.user_id = @user_id
            AND o.status IN ('active', 'paying')
      )
    ORDER BY h.id
    FOR UPDATE
), expired AS (
    UPDATE holds h SET status = 'expired', closed_at = now()
    FROM stale WHERE h.id = stale.id
    RETURNING h.id
), freed AS (
    UPDATE seat_claims c SET live = false
    FROM expired e WHERE c.hold_id = e.id AND c.live
    RETURNING c.seat_id
), cancel AS (
    UPDATE payments p SET status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
    FROM expired e WHERE p.hold_id = e.id AND p.status IN ('creating', 'requires_payment')
    RETURNING p.id
)
SELECT count(*) FROM expired;
```

**Step 5. Insert the hold.** Zero rows means the user already has an open hold for this event, and we answer 409.

```sql
-- name: InsertHold :many
INSERT INTO holds (event_id, user_id, total_cents, expires_at)
VALUES (@event_id, @user_id, @total_cents, now() + make_interval(secs => @hold_seconds::int))
ON CONFLICT (event_id, user_id) WHERE status IN ('active', 'paying') DO NOTHING
RETURNING id, expires_at;
```

**Then count what this user has bought.** If that and the new seats are more than the event's `max_seats_per_user`, roll back and answer 422. This has to come after step 5. While our new hold is open, this user can have no other one. A payment that is just turning their hold before into a booking still occupies the unique index, so step 5 waits for it, and this statement then sees its booking. [ADR 0019](adr/0019-a-limit-per-person.md) says why counting first is not enough.

```sql
-- name: CountBookedSeats :one
SELECT count(*)
FROM bookings b JOIN booking_seats bs ON bs.booking_id = b.id
WHERE b.user_id = @user_id AND b.event_id = @event_id
  AND b.status IN ('pending_capture', 'confirmed');
```

**Step 6. Claim the seats.** If fewer rows are inserted than seats requested, roll back everything and answer 409. This gives all or nothing.

```sql
-- name: InsertSeatClaims :execrows
INSERT INTO seat_claims (hold_id, seat_id)
SELECT @hold_id::uuid, unnest(@seat_ids::bigint[])
ON CONFLICT (seat_id) WHERE live DO NOTHING;
```

**Step 7. Store the response with the key and commit.**

```sql
-- name: StoreIdempotentResponse :exec
UPDATE idempotency_keys
SET response_status = @response_status, response_body = @response_body
WHERE user_id = @user_id AND key = @key;
```

### Why this is safe under concurrent requests

- **Two people want the same seat.** The unique index allows one live claim per seat. Postgres enforces this whatever our code does, so a bug in steps 2 to 4 can cause a wrong 409 but not an oversold seat.
- **Seats are locked in the same order by everyone.** Two overlapping requests can't each hold what the other needs. With `NOWAIT`, the request that finds a locked seat fails at once, so 1,000 people clicking one seat don't queue up and use every database connection.
- **At least one overlapping request can win.** `SKIP LOCKED` would not give this. Two requests for seats A and B could each lock one and both fail.
- **Expiry is decided under the hold's row lock.** After waiting for a lock, Postgres re-checks the `WHERE` clause against the newest version of the row. If checkout extended the hold in the meantime, it no longer matches and stays alive.
- **`FOR NO KEY UPDATE`, not `FOR UPDATE`.** Inserting into `booking_seats` takes a `KEY SHARE` lock on the seat through its foreign key. That conflicts with `FOR UPDATE` but not with `FOR NO KEY UPDATE`, so bookings and holds don't block each other.
- **Lock order is always seats, then holds, then payments.** Every transaction follows it.

### What a failed request stores

Failures roll back, so the key is not kept and a retry is evaluated again. This differs from Stripe, which stores errors too. The reason is that a 409 for a busy seat should not be frozen for 24 hours when the seat may free up in seconds.

## Expiring holds (the sweeper)

Runs every second on each worker. `SKIP LOCKED` lets several workers run at once without a leader, and skips a hold that is being paid for at this moment.

```sql
-- name: SweepExpiredHolds :one
WITH stale AS (
    SELECT h.id
    FROM holds h
    WHERE h.status IN ('active', 'paying') AND h.expires_at <= now()
    ORDER BY h.expires_at
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
), expired AS (
    UPDATE holds h SET status = 'expired', closed_at = now()
    FROM stale WHERE h.id = stale.id
    RETURNING h.id
), freed AS (
    UPDATE seat_claims c SET live = false
    FROM expired e WHERE c.hold_id = e.id AND c.live
    RETURNING c.seat_id
), cancel AS (
    UPDATE payments p SET status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
    FROM expired e WHERE p.hold_id = e.id AND p.status IN ('creating', 'requires_payment')
    RETURNING p.id
)
SELECT count(*) FROM expired;
```

## Releasing a hold

```sql
-- name: ReleaseHold :one
WITH released AS (
    UPDATE holds h SET status = 'released', closed_at = now()
    WHERE h.id = @hold_id AND h.user_id = @user_id AND h.status IN ('active', 'paying')
    RETURNING h.id
), freed AS (
    UPDATE seat_claims c SET live = false
    FROM released r WHERE c.hold_id = r.id AND c.live
    RETURNING c.seat_id
), cancel AS (
    UPDATE payments p SET status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
    FROM released r WHERE p.hold_id = r.id AND p.status IN ('creating', 'requires_payment')
    RETURNING p.id
)
SELECT count(*) FROM released;
```

## Starting checkout

One transaction: claim the idempotency key, extend the hold, insert the payment, store the response, commit. The Stripe call happens after the commit, so no transaction is open during a network call. If the process dies in between, the payment worker finds the `creating` row and finishes the job.

```sql
-- name: StartPayment :many
UPDATE holds h
SET status = 'paying', expires_at = now() + make_interval(secs => e.payment_seconds)
FROM events e
WHERE h.id = @hold_id AND h.user_id = @user_id AND e.id = h.event_id
  AND h.status = 'active' AND h.expires_at > now()
RETURNING h.id, h.total_cents, h.expires_at;

-- name: InsertPayment :one
INSERT INTO payments (hold_id, amount_cents, currency, next_attempt_at)
VALUES (@hold_id, @amount_cents, 'usd', now() + interval '15 seconds')
RETURNING id;

-- name: SetPaymentCreated :execrows
UPDATE payments
SET provider_ref = @provider_ref, status = 'requires_payment', updated_at = now()
WHERE id = @id AND status = 'creating';

-- name: CancelLatePayment :execrows
UPDATE payments
SET provider_ref = @provider_ref, status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
WHERE id = @id AND provider_ref IS NULL AND status IN ('cancel_pending', 'canceled');
```

A hold can enter `paying` only once, so the extension happens only once. The longest anyone can keep seats without paying is `hold_seconds + payment_seconds`, 15 minutes by default.

If `SetPaymentCreated` changes no row, either the other process was faster and stored the same reference, or the hold ended while Stripe was creating the PaymentIntent. In the second case `CancelLatePayment` records the reference so the worker can cancel it, even if the worker had already marked the payment `canceled` because there was nothing to cancel yet.

The browser only ever gets the client secret of the PaymentIntent stored in `provider_ref`. If an error from Stripe leads to a second PaymentIntent, nobody can pay the one that isn't stored.

## Confirming a booking

Runs when a webhook or the payment worker learns that Stripe has authorized the full amount. Both paths call the same code.

```sql
-- name: LockHoldForPayment :one
SELECT h.id, h.status, h.user_id, h.total_cents, p.id AS payment_id
FROM payments p JOIN holds h ON h.id = p.hold_id
WHERE p.provider_ref = @provider_ref
FOR UPDATE OF h;

-- name: BookHold :one
WITH booked AS (
    UPDATE holds h SET status = 'booked', closed_at = now()
    WHERE h.id = @hold_id AND h.status = 'paying'
    RETURNING h.id, h.event_id, h.user_id, h.total_cents
), booking AS (
    INSERT INTO bookings (hold_id, event_id, user_id, total_cents)
    SELECT id, event_id, user_id, total_cents FROM booked
    RETURNING id
), pay AS (
    UPDATE payments p SET status = 'capture_pending', next_attempt_at = now(), updated_at = now()
    FROM booked b WHERE p.hold_id = b.id
    RETURNING p.id
)
SELECT id FROM booking;

-- name: InsertBookingSeats :execrows
INSERT INTO booking_seats (seat_id, booking_id)
SELECT c.seat_id, @booking_id::uuid
FROM seat_claims c
WHERE c.hold_id = @hold_id AND c.live;

-- name: MarkCancelPending :execrows
UPDATE payments SET status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
WHERE hold_id = @hold_id AND status IN ('creating', 'requires_payment');
```

What the code does with the locked hold:

| Hold status | Action |
| --- | --- |
| `paying` | Book it, even if `expires_at` has just passed. Nobody else can own the seats until the hold's status changes, and we hold its lock. If `booking_seats` still refuses a seat as sold, which the claims make impossible, release the hold and cancel the payment, because trying again can't help. |
| `booked` | Duplicate event. Commit and do nothing. |
| `expired`, `released` | The seats are gone. Make sure the payment is `cancel_pending`. No money has been taken. |
| `paying`, but the amount or currency is wrong | Release the hold, which cancels the payment, and log an error. |
| `active` | Impossible, because a payment only exists after checkout. Log an error. |

### Why this is safe

- The sweeper, a user cancelling, and a payment arriving all need the same hold row lock. One goes first, and the others then see the new status.
- Duplicate webhooks lock the same row, and the second sees `booked`. If that check were removed, `bookings.hold_id UNIQUE` would still reject it.
- If the process dies before the commit, nothing happened, and the webhook or the worker tries again. If it dies after, the row is `capture_pending` and the worker captures it.

## Finishing payments

`payments.status` is the work queue. The worker leases rows, calls Stripe with no transaction open, then records the result. If a worker dies, its lease runs out and another takes the row.

```sql
-- name: LeasePaymentWork :many
UPDATE payments p
SET attempts = p.attempts + 1, next_attempt_at = now() + interval '30 seconds', updated_at = now()
WHERE p.id IN (
    SELECT q.id FROM payments q
    WHERE q.status IN ('creating', 'requires_payment', 'capture_pending', 'cancel_pending', 'refund_pending')
      AND q.next_attempt_at <= now()
    ORDER BY q.next_attempt_at
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
)
RETURNING p.id, p.hold_id, p.provider_ref, p.amount_cents, p.status, p.attempts;

-- name: MarkCaptured :many
-- Returns the booking that is now confirmed, with a ticket for each of its seats.
-- No row means that someone else was faster.
WITH paid AS (
    UPDATE payments p SET status = 'captured', updated_at = now()
    WHERE p.id = @id AND p.status = 'capture_pending'
    RETURNING p.hold_id
), confirmed AS (
    UPDATE bookings b SET status = 'confirmed'
    FROM paid WHERE b.hold_id = paid.hold_id AND b.status = 'pending_capture'
    RETURNING b.id
), printed AS (
    INSERT INTO tickets (booking_id, seat_id)
    SELECT confirmed.id, bs.seat_id FROM confirmed JOIN booking_seats bs ON bs.booking_id = confirmed.id
)
SELECT id FROM confirmed;

-- name: MarkCanceled :execrows
UPDATE payments SET status = 'canceled', updated_at = now()
WHERE id = @id AND status = 'cancel_pending';
```

| Status | What the worker does |
| --- | --- |
| `creating` | Repeat the create call with the same Stripe idempotency key, then store the reference. |
| `requires_payment` | Ask Stripe for the current state. If authorized, confirm the booking. This is what covers a dead webhook endpoint. |
| `capture_pending` | Capture. On success, `MarkCaptured`. |
| `cancel_pending` | Cancel the PaymentIntent. On success, `MarkCanceled`. |
| `refund_pending` | Refund. Reached when someone [cancels a booking](#canceling-a-booking), or when canceling an authorization finds that the money was already taken, for example by hand in the dashboard. The hourly audit uses it too. |

**An error never decides anything.** A call that fails may still have worked. So after any error from a capture or cancel, the worker reads the PaymentIntent, and only its status decides what happens.

**Which idempotency key to use next.** Stripe stores its answer under the key, even a 500, and would only repeat it. So after an answer that says no, `RecordPaymentFailure` raises `key_version`, which gives the next attempt a new key. If no answer came back, or a 409 or 429, the same key is used again.

```sql
-- name: RecordPaymentFailure :exec
UPDATE payments
SET last_error = @last_error,
    key_version = @key_version,
    next_attempt_at = now() + interval '5 seconds',
    updated_at = now()
WHERE id = @id AND status = @status AND key_version <= @key_version;
```

If a capture is refused for good, for example because the authorization was voided, `FailCapture` runs in a transaction that has locked the hold. It sets the payment to `failed` and the booking to `capture_failed`, deletes its `booking_seats`, clears `live` on its claims and sets the hold to `released`. If the PaymentIntent could still be paid, it is canceled first.

```sql
-- name: LockHold :one
SELECT id FROM holds WHERE id = @hold_id FOR UPDATE;

-- name: FailCapture :one
WITH failed AS (
    UPDATE payments p SET status = 'failed', last_error = @last_error, updated_at = now()
    WHERE p.id = @id AND p.status = 'capture_pending'
    RETURNING p.hold_id
), booking AS (
    UPDATE bookings b SET status = 'capture_failed'
    FROM failed f WHERE b.hold_id = f.hold_id AND b.status = 'pending_capture'
    RETURNING b.id
), unsold AS (
    DELETE FROM booking_seats bs USING booking b WHERE bs.booking_id = b.id
    RETURNING bs.seat_id
), freed AS (
    UPDATE seat_claims c SET live = false
    FROM failed f WHERE c.hold_id = f.hold_id AND c.live
    RETURNING c.seat_id
), released AS (
    UPDATE holds h SET status = 'released', closed_at = now()
    FROM failed f WHERE h.id = f.hold_id AND h.status = 'booked'
    RETURNING h.id
)
SELECT count(*) FROM released;
```

## The hourly audit

It should never find anything. The worker runs the five [audit queries](#audit-queries) and then lists the PaymentIntents that Stripe created in the last 24 hours. For each one that was paid and not refunded, it looks up the payment.

```sql
-- name: PaymentOfIntent :one
SELECT p.id, p.status, p.provider_ref
FROM payments p
WHERE p.provider_ref = @provider_ref OR p.id = sqlc.narg(payment_id)::uuid
ORDER BY (p.provider_ref = @provider_ref) IS TRUE DESC
LIMIT 1;

-- name: RefundUnbooked :execrows
UPDATE payments p SET status = 'refund_pending', next_attempt_at = now(), updated_at = now()
WHERE p.id = @id AND p.status IN ('captured', 'canceled', 'failed')
  AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.hold_id = p.hold_id AND b.status = 'confirmed');
```

| What it finds | What it does |
| --- | --- |
| The payment is finished, but there is no confirmed booking | `refund_pending`, and the worker refunds it |
| The payment is not finished | Nothing. The worker still decides about it. |
| A second PaymentIntent of a payment we know | Refunds it at once |
| A payment this database doesn't know | Logs a warning and leaves it alone. Another database can use the same sandbox, and its bookings may be fine. |

## Webhook inbox

The handler checks the signature, stores the event and returns 200. A worker does the rest. Only the two event types that lead to a booking are stored, and only the five fields we use, because the full event contains the client secret.

```sql
-- name: InsertWebhookEvent :execrows
INSERT INTO webhook_events (event_id, type, payload)
VALUES (@event_id, @type, @payload)
ON CONFLICT (event_id) DO NOTHING;

-- name: LeaseWebhookEvents :many
UPDATE webhook_events w
SET attempts = w.attempts + 1, next_attempt_at = now() + interval '30 seconds'
WHERE w.event_id IN (
    SELECT q.event_id FROM webhook_events q
    WHERE q.processed_at IS NULL AND q.next_attempt_at <= now()
    ORDER BY q.next_attempt_at
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
)
RETURNING w.event_id, w.type, w.payload, w.attempts;

-- name: MarkWebhookProcessed :exec
UPDATE webhook_events SET processed_at = now() WHERE event_id = @event_id;
```

The worker deletes events 30 days after they were processed. Stripe sends one again for at most three days.

## Sign-in codes and emails

These two tables came with migration `00006`. [ADR 0016](adr/0016-sign-in-with-an-email-code.md) explains them.

- `sign_in_codes` has one row per code that was asked for: its hash, the email address, the attempts and when it was used. The queries are in `api/db/queries/sign_in_codes.sql`. `TrySignInCode` counts the attempt and compares the hash in one `UPDATE`. The row lock makes guesses at the same moment wait for each other, so no more than five are ever compared. Rows are deleted after 2 hours.
- `emails` has one row per email that is not sent yet, with the pictures in it. The worker leases rows as it does with webhooks and deletes each one after sending it.

## Tickets

Migration `00007` added this table. It also made tickets for bookings that were already confirmed. [ADR 0017](adr/0017-signed-ticket-codes.md) explains the code that people show at the entrance.

```sql
CREATE TABLE tickets (
    id         bigint PRIMARY KEY DEFAULT ('x' || left(replace(gen_random_uuid()::text, '-', ''), 12))::bit(48)::bigint
               CHECK (id BETWEEN 0 AND 281474976710655),
    booking_id uuid NOT NULL REFERENCES bookings (id),
    seat_id    bigint NOT NULL REFERENCES seats (id),
    used_at    timestamptz, -- when it was scanned at the gate, NULL means not yet
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (booking_id, seat_id)
);
```

- `MarkCaptured` adds the tickets in the statement that confirms the booking. So nobody has a ticket before their money was taken, and nobody who paid is without one.
- The email with the tickets is stored in the same transaction. If that fails, the booking isn't confirmed either, and the worker tries again.
- The signature is not in the table, because it is calculated from the id each time.
- `bookings_user_idx` finds the orders of one person. `UserBookings` always filters by the signed-in user, so someone else's order is answered like one that doesn't exist.

### Scanning at the gate

Migration `00008` added `scan_id uuid` to `tickets`, the id of the scan that used the ticket. A check constraint makes sure that `used_at` and `scan_id` are either both set or both `NULL`. The gate runs these two statements for each scan, and [ADR 0018](adr/0018-one-scan-per-ticket.md) explains them.

```sql
-- name: UseTicket :exec
-- Marks a ticket as used, if nobody has used it yet. Scans of one ticket at the
-- same moment wait for each other on its row. Postgres then checks the condition
-- again for each one, and used_at is no longer NULL. So one scan at most changes
-- the row, and ScannedTicket says which.
UPDATE tickets t SET used_at = now(), scan_id = @scan_id::uuid
FROM bookings b
WHERE t.id = @ticket_id AND t.used_at IS NULL
  AND b.id = t.booking_id AND b.status = 'confirmed' AND b.event_id = @event_id;

-- name: ScannedTicket :one
SELECT t.used_at, t.scan_id, b.event_id, sec.name AS section_name, s.row_label, s.seat_number
FROM tickets t
JOIN bookings b ON b.id = t.booking_id
JOIN seats s ON s.id = t.seat_id
JOIN sections sec ON sec.id = s.section_id
WHERE t.id = @ticket_id AND b.status = 'confirmed';
```

- The person gets in if `scan_id` in the second answer is the id of this scan. That is also true when the same scan is sent again.
- [Canceling a booking](#canceling-a-booking) deletes its tickets `WHERE used_at IS NULL` and checks that all of them were deleted. A scan at the same time waits for the delete and then finds no ticket. A lock alone, or a new status of the booking alone, would not stop it: Postgres checks the condition again only if the row in `tickets` itself has changed.

## Canceling a booking

Migration `00010` made this possible, and [ADR 0020](adr/0020-cancel-frees-the-seats-first.md) says why it works this way. These four statements run in one transaction. No Stripe call is part of it.

```sql
-- name: LockHoldOfBooking :one
SELECT h.id FROM bookings b JOIN holds h ON h.id = b.hold_id
WHERE b.id = @booking_id AND b.user_id = @user_id
FOR UPDATE OF h;

-- name: BookingToCancel :one
-- A statement of its own, because the one above may have waited. It would still
-- show the booking as it was before the wait.
SELECT b.status,
       (SELECT count(*) FROM booking_seats bs WHERE bs.booking_id = b.id) AS seats,
       (now() + make_interval(secs => @notice_seconds) <= e.starts_at)::boolean AS in_time
FROM bookings b JOIN events e ON e.id = b.event_id
WHERE b.id = @booking_id;

-- name: DeleteUnusedTickets :execrows
-- If a gate is scanning a ticket right now, this waits and then doesn't count it.
-- If this comes first, the gate finds no ticket.
DELETE FROM tickets WHERE booking_id = @booking_id AND used_at IS NULL;

-- name: CancelBooking :one
-- Sample bookings have no payment, and then there is nothing to refund.
WITH canceled AS (
    UPDATE bookings b SET status = 'canceled', canceled_at = now()
    WHERE b.id = @booking_id AND b.status = 'confirmed'
    RETURNING b.id, b.hold_id
), unsold AS (
    UPDATE booking_seats bs SET live = false
    FROM canceled c WHERE bs.booking_id = c.id
), freed AS (
    UPDATE seat_claims sc SET live = false
    FROM canceled c WHERE sc.hold_id = c.hold_id
), released AS (
    UPDATE holds h SET status = 'released', closed_at = now()
    FROM canceled c WHERE h.id = c.hold_id AND h.status = 'booked'
    RETURNING h.id
), refund AS (
    UPDATE payments p SET status = 'refund_pending', next_attempt_at = now(), updated_at = now()
    FROM canceled c WHERE p.hold_id = c.hold_id AND p.status = 'captured'
)
SELECT count(*) FROM released;
```

- **The lock on the hold decides who comes first.** A second click waits for it, then reads `canceled` and changes nothing, so there is one refund. The status is read in a second statement, because a statement that has waited for a lock [reads only the locked row again](https://www.postgresql.org/docs/current/transaction-iso.html#XACT-READ-COMMITTED), not the ones joined to it.
- **It frees its own rows, never a seat by its id.** By the time a repeated request arrives, the seat can belong to someone else. `make test-holds` also runs a version that frees seats by id, and there two people have one seat.
- **The tickets settle the race with the gate.** If fewer tickets are deleted than there are seats, someone is already inside. The transaction is rolled back, and the other tickets are valid again.
- **The seats don't wait for the refund.** They are on sale again after the commit. The payment is `refund_pending`, which the worker already knew. If Stripe fails, the worker tries again, and Stripe refuses to refund a charge twice.
- The lock order is hold, then payment, as everywhere. Someone who asks for one of the seats at that moment is refused or gets it after the commit.
- Sample bookings have no payment. For them there is nothing to refund, and `refund` is missing in the answer.

## Seat map

A hold that has expired but has not been swept already shows as available, because a request for that seat would succeed. `GET /api/holds/{id}` is stricter. A hold in `paying` shows as `expired` only once it has really ended, because until then its payment can still win.

```sql
-- name: SeatStates :many
SELECT s.id,
       (CASE WHEN h.status = 'booked' THEN 'sold'
             WHEN h.expires_at > now() THEN 'held'
             ELSE 'available' END)::text AS state
FROM seats s
LEFT JOIN seat_claims c ON c.seat_id = s.id AND c.live
LEFT JOIN holds h ON h.id = c.hold_id
WHERE s.event_id = @event_id
ORDER BY s.id;
```

## Audit queries

The load test and failure demo run these at the end. Each must return zero rows.

```sql
-- name: AuditSeatsSoldTwice :many
SELECT bs.seat_id, count(*) AS times_sold
FROM booking_seats bs JOIN bookings b ON b.id = bs.booking_id
WHERE b.status IN ('pending_capture', 'confirmed')
GROUP BY bs.seat_id HAVING count(*) > 1;

-- name: AuditClaimDrift :many
SELECT c.hold_id, c.seat_id, c.live, h.status
FROM seat_claims c JOIN holds h ON h.id = c.hold_id
WHERE c.live <> (h.status IN ('active', 'paying', 'booked'));

-- name: AuditBookingMismatch :many
-- A booking has the seats of its hold for as long as it is valid, and then none.
SELECT b.id, b.hold_id
FROM bookings b JOIN holds h ON h.id = b.hold_id
WHERE (b.status IN ('pending_capture', 'confirmed')) <> (h.status = 'booked')
   OR (SELECT count(*) FROM booking_seats bs WHERE bs.booking_id = b.id AND bs.live)
   <> (SELECT count(*) FROM seat_claims c WHERE c.hold_id = b.hold_id AND c.live);

-- name: AuditCapturedWithoutBooking :many
SELECT p.id, p.provider_ref
FROM payments p LEFT JOIN bookings b ON b.hold_id = p.hold_id AND b.status = 'confirmed'
WHERE p.status = 'captured' AND b.id IS NULL;

-- name: AuditTicketMismatch :many
-- A confirmed booking has one ticket for each of its seats, and no other has any.
SELECT coalesce(bs.booking_id, t.booking_id)::uuid AS booking_id, coalesce(bs.seat_id, t.seat_id)::bigint AS seat_id
FROM (
    SELECT s.booking_id, s.seat_id
    FROM booking_seats s JOIN bookings b ON b.id = s.booking_id
    WHERE b.status = 'confirmed'
) bs
FULL JOIN tickets t ON t.booking_id = bs.booking_id AND t.seat_id = bs.seat_id
WHERE bs.seat_id IS NULL OR t.id IS NULL;
```

The first query can never return a row while the unique index on `booking_seats` exists, so on its own it proves little. The load test also counts successful bookings from the client side, per seat, and compares the two. See [TESTING.md](TESTING.md).

## What was tested during planning

The SQL was extracted from this page, turned into Go code with sqlc, and run with pgx 5.14.1 against Postgres 16.16 on a 4-core machine.

| Test | Result |
| --- | --- |
| 300 users, 400 seats, 15 seconds, random overlapping requests of 1 to 6 seats, cancels, abandoned holds, checkouts timed to race the expiry, 3 copies of each payment event, 2 sweepers | 3,575 holds, 192 bookings. No seat sold twice by either count, no deadlocks, all audit queries empty. |
| The same with the sweeper turned off | 3,145 holds, 238 bookings, same clean result. Expired seats were still resold, which confirms that a late sweep blocks nothing. |
| 100 users asking for overlapping pairs of 3 seats, 50 rounds | Exactly one winner every round. |
| 50 parallel requests with the same idempotency key | One hold, and all 50 got the same id. |
| Seat map query | 0.7 ms for 500 seats, 11.6 ms for 20,000. |

This was throwaway code to check the design. The real tests are in [TESTING.md](TESTING.md). They run on Postgres 18 and also cover what planning left out: permanent capture failure and the payment worker's lease recovery.
