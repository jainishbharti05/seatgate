# 0012. Go libraries

Status: accepted, 2026-12-27

**Compared with the first brief:** agree with nearly all. goose is chosen over golang-migrate.

## Context

Versions and maintenance were checked before choosing. Versions and dates are from the Go module proxy on 2026-12-27. Go is at 1.27.5, and none of these needs a newer version.

## Decision

| Library | Version | Released | Verdict |
| --- | --- | --- | --- |
| go-chi/chi v5 | 5.5.0 | 2026-10-14 | Keep. Go's own router handles paths and methods now, but chi's route groups and throttle are worth one dependency. |
| jackc/pgx v5 with pgxpool | 5.14.1 | 2026-12-26 | Keep |
| sqlc | 1.32.0 | 2026-12-23 | Keep. It compiled every query in this plan. |
| pressly/goose v3 | 3.30.2 | 2026-11-25 | Choose this. It runs as a library from our binary and has a session lock, so two instances can't migrate at once. |
| golang-migrate v4 | 4.20.1 | 2026-09-09 | Maintained, but not needed |
| redis/go-redis v9 | 9.24.1 | 2026-11-27 | Keep |
| stripe-go | 87.3.0 | 2026-12-17 | Keep and pin. Major versions arrive every few months, from v84 to v87 this year. |
| golang-jwt/jwt v5 | 5.4.0 | 2026-11-30 | Keep |
| OpenTelemetry Go | 1.48.0 | 2026-12-03 | Keep. Its Prometheus exporter is 0.70.0 and its HTTP client part 0.73.0. |
| exaring/otelpgx | 0.14.0 | 2026-12-03 | Added on day 11. Traces pgx queries and measures the pools. Below 1.0, so pin it. |
| go-redis/extra/redisotel v9 | 9.24.1 | 2026-11-27 | Added on day 11. Part of go-redis. |
| prometheus/client_golang | 1.25.0 | 2026-10-08 | Added on day 11. Serves the metrics page and Go's own numbers. |
| testcontainers-go | 0.45.0 | 2026-11-05 | Keep. Still below 1.0, so pin it. |
| stretchr/testify | 1.12.1 | 2026-08-17 | Keep, using only `require` |
| golang.org/x/time | 0.16.0 | 2026-08-19 | Add, for the in-memory rate limit |

## Alternatives

- **Only the standard library for HTTP and tests.** Possible, but it costs time in a three-week project.
- **An ORM such as GORM.** Hides the SQL, and the SQL is the point here.

## Consequences

- stripe-go's `ConstructEvent` returns an error if the event's API version differs from the library's, which is `2026-12-16.endive`. The webhook endpoint must be created with that version, and `stripe listen` events need checking on day 5.
- sqlc needed table aliases inside multi-step `WITH` queries, or it reported ambiguous columns. The SQL in the plan already has them.
- Only release dates were checked, not issue backlogs or the number of maintainers.
