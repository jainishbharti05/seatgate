# 0006. A waiting room in Redis with a lobby shuffle

Status: accepted, 2026-12-27

**Compared with the first brief:** agree with the random window, but moved before the sale opens.

## Context

Pure first come first served rewards the fastest script. The queue must handle thousands of polls per second without touching Postgres.

## Decision

A Redis sorted set per event. People who join in the lobby before the sale opens get a random place, always the same one for the same person. Later arrivals queue in order behind them. A token bucket in a Lua script controls the admission rate. A signed ticket lets people recover their place if Redis loses its data. Details are in [WAITING_ROOM.md](../WAITING_ROOM.md).

## Alternatives

- **A window after opening.** Nobody can be admitted until it ends.
- **A lottery for everyone.** Fairest against bots, but late arrivals get no sense of a queue.
- **The queue in Postgres.** One less system, but every poll would load the database we are protecting.
- **AWS SQS.** Can't tell someone their position.

## Consequences

- Speed is worthless in the lobby, but many accounts still get many chances.
- Losing Redis pauses admissions. It can't affect seats.
- Lua is harder to debug than Go, so there are two short scripts with their own tests.
