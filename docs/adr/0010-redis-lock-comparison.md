# 0010. Compare Redis locks and Postgres holds in three runs

Status: accepted, 2026-12-27

**Compared with the first brief:** agree, with a third run added.

## Context

If both versions finish with a Postgres unique constraint, neither can oversell, and the comparison only shows speed.

## Decision

Three runs: Postgres holds, Redis locks with the final constraint, and Redis locks without it. Each is also run with a Redis restart and slow payments. The Redis versions are behind a build tag.

### What the Redis versions do

`api/internal/lockbench` has them. They are the design that people usually mean by "lock the seat in Redis":

- Holding seats is one script that does `SET NX PX` for all of them or none. A refused request never reaches Postgres.
- A lock ends by itself. Nothing in Postgres decides who has a seat, so the unique index on live claims is gone. Run C also loses the unique index on `booking_seats`.
- Checkout extends the locks, and refuses if they are gone. The live seat map reads the locks.
- Everything else is the real code: idempotency keys, payments, the worker, the waiting room.

Three choices shape the result:

- **Postgres still gets the same rows for a hold,** because payments need them. A version that keeps the whole hold in Redis until checkout would be faster at holding seats than what we measured.
- **A payment can still win for 30 seconds after its lock ended.** If Postgres ended the hold together with the lock, it would be deciding who owns the seat, which is run A. A shorter time makes this kind of overselling rarer. It doesn't help when Redis loses the locks.
- **Redis restarts empty.** With an append-only file on the same disk, a plain restart loses almost nothing. An empty restart stands for a server that is replaced, or a replica that takes over without the latest writes. ElastiCache has [no append-only file](https://docs.aws.amazon.com/AmazonElastiCache/latest/dg/ParameterGroups.Engine.html).

The trouble is added in two steps, first slow payments and then a Redis restart as well, so the table shows which of them does what. That makes 9 runs.

## Alternatives

- **Two runs.** Can't show why the constraint matters.
- **Look at the lock again right before booking.** The lock can still end between the look and the booking. After a restart, everyone who has paid would be refused.
- **Redlock across several Redis servers.** More to set up, and it still depends on timing.

## Consequences

- The README can say what each design costs and what it risks, with numbers.
- If Redis is faster, we publish that. The claim is that Postgres is safe and fast enough, not that it is fastest.

## Result

Measured on 2026-12-28, details in [LOAD_TESTS.md](../LOAD_TESTS.md#postgres-holds-or-redis-locks). Redis locks alone sold 188 of 500 seats twice when payments were slow, and 414 when Redis also restarted. With the constraint they sold none twice, but up to 232 people got no seats after their card was accepted. Postgres holds had neither problem. Redis refuses taken seats about 20 times faster. Holding a seat was 30 to 40% faster with Redis in this measurement, and about the same in an earlier one. We stay with Postgres.
