# 0008. Refuse early when over capacity

Status: accepted, 2026-12-27

**Compared with the first brief:** agree.

## Context

More work than the database can do makes every request slow, including the ones that would have succeeded.

## Decision

Rate limits, then the waiting room, then a cap on booking requests in progress that answers 429 with `Retry-After`, then separate connection pools with timeouts. chi's `ThrottleWithOpts` has a `RetryAfterFn` and returns 429 by default. This was checked in the v5.5.0 source.

## Alternatives

- **Autoscaling.** Too slow for a spike that lasts a minute, and it moves the overload to Postgres.
- **An unlimited internal queue.** People wait for answers they have stopped caring about.

## Consequences

- Some people see 429 in the worst case. The browser waits and retries by itself.
- The limits are guesses until the first load test.
