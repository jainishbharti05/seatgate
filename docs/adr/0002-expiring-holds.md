# 0002. Expired holds are cleared by the next buyer, then by a sweeper

Status: accepted, 2026-12-27

**Compared with the first brief:** agree with the goal. The mechanism needed a change.

## Context

A late sweep must never block a sale. A partial unique index can't do this alone. Postgres requires index predicates to be [immutable](https://www.postgresql.org/docs/current/sql-createindex.html), so the predicate can't compare `expires_at` with the current time, and an expired hold keeps blocking its seat until a row changes.

## Decision

Creating a hold first expires any stale hold on the requested seats, in the same transaction. A sweeper also runs every second to clean up seats nobody has asked for and to cancel their payments.

## Alternatives

- **Sweeper only.** A stopped worker would freeze seats.
- **Redis key expiry.** Makes Redis part of seat ownership.
- **Postgres `pg_cron`.** Another extension to run, and no faster than one second.

## Consequences

- Selling works with the sweeper off. This was tested.
- The same expiry logic is in two queries, so both have the same tests.
- The seat map shows an expired hold as available straight away, because it is.
