# 0001. Postgres is the only authority on seats

Status: accepted, 2026-12-27

**Compared with the first brief:** agree, with one correction to the constraints.

## Context

Overselling is the failure this project exists to prevent. The check must live where it can't be bypassed or lost.

The brief has two separate constraints: a partial unique index on active holds and a unique constraint on confirmed bookings. Neither can see the other's rows, so a new hold could be created on a seat that is already booked.

## Decision

Each seat has at most one live row in `seat_claims`, enforced by one partial unique index. The same row covers the seat while it is held, being paid for and booked. `booking_seats` keeps the brief's second constraint as an independent safety net. Since [ADR 0020](0020-cancel-frees-the-seats-first.md) it covers only bookings that are not canceled. Redis is never asked who owns a seat.

## Alternatives

- **Two separate constraints, as in the brief.** Leaves the gap above unless application code closes it.
- **A `hold_id` column on `seats`.** Simpler, and one row per seat also prevents overselling. It loses the history of who held what, which the audit queries use. It would be my second choice.
- **`SERIALIZABLE` transactions.** Correct, but conflicts appear as retries, which are most frequent exactly when a sale is busiest.

## Consequences

- A bug in our code can refuse a seat wrongly, but can't sell it twice.
- Every hold costs a Postgres transaction, so Postgres is the limit on booking speed. The waiting room exists to keep demand below it.
- `seat_claims.live` repeats information from `holds.status`. It changes only under the hold's lock, and an audit query checks it.
