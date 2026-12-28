# Architecture

SeatGate sells reserved seats when far more people want them than there are seats. It has three promises, in this order:

1. A seat is never sold twice.
2. Nobody is charged for a seat they didn't get.
3. The system stays responsive under a spike by making people wait instead of falling over.

## Components

```mermaid
flowchart LR
    B[Browser: React app and static waiting page]
    LB[nginx locally, ALB on AWS]
    subgraph Go[One Go binary]
        A1[api instance 1]
        A2[api instance 2]
        W[worker]
    end
    PG[(Postgres: seats, holds, bookings, payments)]
    R[(Redis: queue and rate limits)]
    S[Stripe sandbox, or fakepay in load tests]

    B --> LB
    LB --> A1
    LB --> A2
    A1 --> PG
    A2 --> PG
    A1 --> R
    A2 --> R
    W --> PG
    W --> R
    W --> S
    A1 --> S
    S -- webhooks --> LB
    B -- card details --> S
```

| Component | Job | If it disappears |
| --- | --- | --- |
| `api` | HTTP endpoints, admission token checks, seat map stream. Keeps no state that matters. | The load balancer uses the other instance |
| `worker` | Expires holds, admits people from the queue, processes webhooks, finishes payments, audits every hour | Work waits in Postgres. Another worker can run at any time. |
| Postgres | The only authority on seats and money | Sales stop. Nothing is oversold. |
| Redis | Queue order, admission rate, rate limits | Nobody new is admitted. People already admitted keep buying. |
| `fakepay` | A small server that speaks the part of Stripe's API we use, for tests | Not used with real Stripe |

`api` and `worker` are the same binary started with a different command. That means one image to build, and they can be scaled and killed separately.

## How a purchase flows

```mermaid
sequenceDiagram
    autonumber
    participant U as Browser
    participant A as api
    participant R as Redis
    participant P as Postgres
    participant W as worker
    participant S as Stripe

    U->>A: POST /queue
    A->>R: visit script
    A-->>U: position and ticket
    W->>R: admit script, every 250 ms
    U->>A: GET /queue
    A-->>U: admission token
    U->>A: POST /holds (token, idempotency key)
    A->>P: lock seats, expire stale holds, insert hold and claims
    A-->>U: 201 hold, 5 minute timer
    U->>A: POST /holds/{id}/checkout
    A->>P: hold becomes paying, payment row inserted
    A->>S: create PaymentIntent, manual capture
    A-->>U: client secret
    U->>S: confirm card
    S->>A: webhook, amount_capturable_updated
    A->>P: store event, return 200
    W->>P: hold becomes booked, booking pending_capture
    W->>S: capture
    W->>P: booking confirmed
    U->>A: GET /holds/{id}
    A-->>U: confirmed
```

If the webhook never arrives, the worker asks Stripe directly, first about 15 seconds after checkout and then every 30 seconds. Steps 17 onward are then the same.

The exact SQL is in [DATA_MODEL.md](DATA_MODEL.md) and the queue is in [WAITING_ROOM.md](WAITING_ROOM.md).

## Live seat map

Each api instance runs one loop per event that someone is watching. Every 250 ms it reads all seat states from Postgres, compares them with the previous read and sends only the changes.

- On connecting, the browser gets a full `snapshot`, then `delta` messages. After a reconnect it gets a new snapshot, so there is nothing to replay.
- A comment line is sent every 15 seconds. The load balancer closes idle connections after [60 seconds by default](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/edit-load-balancer-attributes.html).
- A viewer whose connection is too slow for the changes gets a new snapshot instead of a growing backlog.
- When an instance stops, it ends its streams at once and the browsers connect to the other one, each after a random 0.5 to 2.5 seconds. After more failures in a row they wait longer, up to 40 seconds.
- The page closes its stream while it is in the background. Without HTTPS a browser opens only 6 connections to a site, so forgotten tabs would block it.
- The cost is 4 small queries per second per instance for a watched event, whether 10 or 10,000 people watch. A read took 0.7 ms for 500 seats in a planning test.

[ADR 0009](adr/0009-seat-updates-from-postgres.md) explains why updates are not relayed through Redis.

## Staying up under load

Protection is layered, cheapest first:

1. **Static files.** The page itself doesn't touch the API.
2. **Rate limits** per address and per account, listed below.
3. **The waiting room** limits how many people can call the booking endpoints.
4. **A limit on requests in progress** on booking endpoints. When it is full, the API answers 429 with `Retry-After`.
5. **Separate Postgres pools**, so seat map reads can't starve bookings.
6. **Timeouts** on every query, lock wait and Stripe call.

| Pool, per process | Connections | Used by |
| --- | --- | --- |
| booking (api) | 20 | holds and checkout |
| read (api) | 4 | events, seat map and its live changes, bookings, admin, webhook inbox |
| worker | 8 | sweeper, payments, webhooks |

Two api instances and one worker use at most 56 connections. Check this against `max_connections` on the smallest RDS size before the AWS run.

**Rate limits**

| Counted per | Requests per minute | At once |
| --- | --- | --- |
| Address, for everything under `/api` | 1,200 | 600 |
| Address, for signing in | 60 | 30 |
| Address, for signing in as admin | 10 | 10 |
| Account, for everything after signing in | 120 | 60 |

- The limits per address are generous, because an office or a phone network can share one. `IP_LIMIT_PER_MINUTE` and `SIGN_IN_LIMIT_PER_MINUTE` change them. An IPv6 address counts as its /64 network, because one customer has all of it.
- The limit per account is twice what the page asks while it waits for a payment, so two open tabs are fine.
- Redis holds the counts, so all api instances share them. If Redis doesn't answer within 100 ms, each instance counts in its own memory and tries Redis again once a second. With two instances, someone can then send up to twice as much.
- Stripe's webhooks and the health checks are not limited.

**The limit on requests in progress** is per api instance: 40 run, twice the size of the booking pool, and 40 more wait for up to a second. Everyone else gets 429 at once. Checkout has its own 40, because it waits for Stripe, and a slow Stripe must not stop people from holding seats.

**In the browser**, a 429 is not an error at first. The page waits as long as `Retry-After` says plus up to half a second, and sends the same request with the same idempotency key. After 15 seconds it tells the visitor. The waiting page keeps asking and keeps the place.

## Admin page

`/admin` creates events, changes the admission rate and shows the queue and the sales. Its code is a separate file that shoppers don't load.

- There is one admin. The name and a bcrypt hash of the password come from the configuration. Without a hash nobody can sign in.
- The session is a signed cookie like the shoppers' one, but it lasts 12 hours, is sent only to `/api/admin`, and ends when the password changes. Signing out deletes it from the browser. A copy of it would work until it ends, because the server stores no sessions.
- The browser chooses the id of a new event. If the answer gets lost, sending it again finds the event instead of making a second one.
- An event has at most 5,000 seats. Load tests cover 500, so test a larger one before you rely on it.
- The page asks for new numbers one second after the last answer. The sales come from Postgres and the queue from Redis, so without Redis the sales are still there.
- A new rate is stored in Postgres. The worker reads it at its next run, within 250 ms, and the api instances within 5 seconds.

## Security basics

- Sessions are signed cookies with `HttpOnly`, `Secure` and `SameSite=Lax`. Only Docker Compose turns `Secure` off, because localhost has no HTTPS. Changing requests also go through Go's `http.CrossOriginProtection`.
- Card details go from the browser to Stripe and never reach our server.
- Webhook signatures are checked against the raw body. Requests larger than 64 KB are rejected.
- The client IP is the last entry of `X-Forwarded-For`, which our own load balancer sets. The api must not be reachable without one.
- Stripe keys exist only in a local `.env`. The process refuses to start if the key doesn't begin with `sk_test_` or `rk_test_`.

## Observability

- **Logs:** JSON through `log/slog`, with request id, trace id, event id and hold id. Never emails, tokens or client secrets.
- **Traces:** OpenTelemetry to Jaeger in Docker Compose. One trace covers a hold request including its SQL. Webhook work starts a new trace linked to the payment id.
- **Metrics:** the OpenTelemetry metrics SDK with a Prometheus endpoint, plus Prometheus and Grafana in Compose.

| Metric | Alert |
| --- | --- |
| `seatgate_queue_length` | Above 5,000 for 2 minutes, or not shrinking for 2 minutes while seats remain |
| `seatgate_booking_requests_total` by result | Server errors above 1% for 1 minute. A 409 for a taken seat is not an error. |
| `seatgate_hold_expiry_lag_seconds` | Oldest expired hold not yet swept is over 5 seconds |
| `seatgate_payment_oldest_unfinished_seconds` | Over 120 seconds past its due time |
| `seatgate_audit_violations` | Anything above 0 |

## Where it runs

| Place | Purpose | Cost |
| --- | --- | --- |
| Docker Compose on a laptop | Development, the failure demo, the video, real Stripe sandbox payments | None |
| GitHub Actions | Tests on each push, and a load test anyone can re-run | Free, because the repository is public |
| AWS, one session of a few hours | Numbers with the load generator on a separate machine | Covered by credits if the account has them |

[ADR 0013](adr/0013-hosting-without-extra-cost.md) has the AWS details and what happens if it has none.
