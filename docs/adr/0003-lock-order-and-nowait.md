# 0003. Lock seats in a fixed order and don't wait

Status: accepted, 2026-12-27

**Compared with the first brief:** new decision, not in the brief.

## Context

Requests for several seats overlap. Without a rule, two of them can each hold a seat the other needs, which is a deadlock. And if 1,000 people click the same seat, waiting for the lock would use up every database connection.

## Decision

Lock the seat rows ordered by id with `FOR NO KEY UPDATE NOWAIT`. If any is locked, answer 409 at once. All transactions take locks in the order seats, holds, payments.

## Alternatives

- **Wait for the lock.** Fair, but one popular seat can block the pool.
- **`SKIP LOCKED`.** Two requests for the same pair can each lock one seat, and both fail.
- **No seat locks, only the index.** Still safe, but losers do more work and can block each other in the index.

## Consequences

- Now and then someone gets a 409 because of a request that then fails itself. They click again.
- No deadlocks in 6,700 holds under contention during planning.
