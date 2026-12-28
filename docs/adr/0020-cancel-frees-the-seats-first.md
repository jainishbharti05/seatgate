# 0020. Canceling frees the seats at once, the refund follows

Status: accepted, 2026-12-28.

**Compared with the first brief:** not in it. Added with the second set of features. It changes one rule: a seat is booked at most once at a time, instead of at most once ever.

## Context

People want their money back when they can't come, and the seats should go to someone else. Three things can go wrong: the seat ends up with two owners, the money goes back twice or never, or someone gets in and is refunded too.

## Decision

- **One transaction in Postgres does everything except the refund.** It locks the hold, checks that the start is at least 24 hours away, deletes the unused tickets, frees the seats and marks the payment `refund_pending`.
- **The payment worker sends the refund.** It already did that for payments without a booking, with retries and an idempotency key.
- **`booking_seats` keeps canceled bookings.** Its primary key on the seat became a unique index over live rows, like the one on `seat_claims`. That index, which prevents overselling, is unchanged.
- **Only the whole booking**, and not once a ticket was scanned.
- **No idempotency key.** Canceling a booking twice means the same as once, so a repeated request gets the same answer.

## Alternatives

- **Refund first, then free the seats.** Nobody could buy the seats while Stripe is slow, and a crash in between leaves someone with the money and the tickets.
- **Delete the rows of canceled bookings.** Keeps the old primary key, but loses who had which seat.
- **Mark the tickets as canceled.** The gate would have to look at one more column. Without the row, it can't let anyone in.
- **Cancel single seats.** Needs partial refunds and a booking that changes. Not worth it here.

## Consequences

- If Stripe fails for a long time, the seats are sold again before the refund arrives. The money for it was already taken, so nothing is lost, and an alert fires.
- The start of a show can't be changed in this project. If that is added, people need a way to cancel after a change too.
- Nobody gets an email about it. The page of the order says what happened and whether the refund is done.
