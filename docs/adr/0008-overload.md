# 0008. Refuse early when over capacity

Status: accepted, 2026-12-27

**Compared with the first brief:** agree.

## Context

More work than the database can do makes every request slow, including the ones that would have succeeded.

## Decision

Rate limits, then the waiting room, then a cap on booking requests in progress that answers 429 with `Retry-After`, then separate connection pools with timeouts. The cap is about 25 lines of our own. chi's `ThrottleWithOpts` does the same, but it always answers in plain text, and clients rely on one JSON error format. This was checked in the v5.5.0 source.

Checkout has a cap of its own. It waits for Stripe, and with a shared one a slow Stripe would also stop people from holding seats.

## Alternatives

- **Autoscaling.** Too slow for a spike that lasts a minute, and it moves the overload to Postgres.
- **An unlimited internal queue.** People wait for answers they have stopped caring about.

## Consequences

- Some people see 429 in the worst case. The browser waits and retries by itself.
- The rate limits are estimates of what the page needs, times a margin. Real traffic would show whether shared addresses need more.
