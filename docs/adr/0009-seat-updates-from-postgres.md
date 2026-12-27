# 0009. Seat map updates are read from Postgres, not relayed by Redis

Status: accepted, 2026-12-27

**Compared with the first brief:** disagree. This replaces the Redis relay.

## Context

The brief sends updates through Redis in 250 ms batches. Each change would then be written twice, to Postgres and to Redis. If the process dies between the two, or Redis pub/sub drops a message, the map stays wrong until something corrects it. Expiry also changes a seat with no write at all.

## Decision

Each api instance reads all seat states from Postgres every 250 ms for events that have viewers, and sends the differences over server-sent events.

## Alternatives

- **Redis pub/sub.** Can lose messages, so a periodic full read is needed anyway. At that point the full read is enough.
- **An outbox table.** Reliable, but more code for the same picture.
- **Postgres `LISTEN/NOTIFY`.** Holds a connection per instance and still misses changes caused by time passing.
- **WebSockets.** Two-way, which we don't need.

## Consequences

- Nothing to lose or repair, and the map keeps working without Redis.
- The load depends on instances and events, not on viewers. At 0.7 ms per read for 500 seats it is negligible. At 20,000 seats a read takes 11.6 ms, still acceptable. For many large events at once this should be revisited.
- The map can be up to 250 ms old. Creating a hold checks the truth.
