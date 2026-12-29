# Architecture

SeatGate sells reserved seats when far more people want them than there are seats. It has three promises, in this order:

1. A seat is never sold twice.
2. Nobody is charged for a seat they didn't get.
3. The system stays responsive under a spike by making people wait instead of falling over.

## Components

```mermaid
flowchart LR
    B[Browser: React app and static waiting page]
    LB[nginx]
    subgraph Go[One Go binary]
        A1[api instance 1]
        A2[api instance 2]
        W[worker]
    end
    PG[(Postgres: seats, holds, bookings, payments)]
    R[(Redis: queue and rate limits)]
    S[Stripe sandbox, or fakepay in load tests]
    M[Mailpit: local mail server]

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
    W -- emails --> M
    A1 --> S
    A2 --> S
    S -- webhooks --> LB
    B -- card details --> S
```

| Component | Job | If it disappears |
| --- | --- | --- |
| `api` | HTTP endpoints, admission token checks, seat map stream. Keeps no state that matters. | The load balancer uses the other instance |
| `worker` | Expires holds, admits people from the queue, processes webhooks, finishes payments, sends emails, audits every hour | Work waits in Postgres. Another worker can run at any time. |
| Postgres | The only authority on seats and money | Sales stop. Nothing is oversold. |
| Redis | Queue order, admission rate, rate limits | Nobody new is admitted. People already admitted keep buying. |
| Mailpit | Catches the emails and shows them at localhost:8025 | Emails wait in Postgres. Nobody new can sign in. |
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
    A->>P: lock seats, expire stale holds, insert hold, check the limit per person, insert claims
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
- A comment line is sent every 15 seconds. nginx closes silent ones after a minute here, and an AWS load balancer after [60 seconds by default](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/edit-load-balancer-attributes.html).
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
6. **Timeouts** on every query, lock wait and Stripe call, and on clients that send or read very slowly. Postgres ends a transaction that does nothing for 10 seconds, so an instance that hangs can't keep seats locked.

| Pool, per process | Connections | Used by |
| --- | --- | --- |
| booking (api) | 20 | holds, checkout and canceling |
| read (api) | 4 | sign-in, events, seat map and its live changes, bookings, admin, webhook inbox |
| monitor (api) | 1 | metrics, only with `METRICS_ADDR` |
| worker | 8 | sweeper, payments, webhooks, emails |

Two api instances and one worker use at most 58 connections. Postgres allows 100 by default, and the AWS setup sets the same.

**Rate limits**

| Counted per | Requests per minute | At once |
| --- | --- | --- |
| Address, for everything under `/api` | 1,200 | 600 |
| Address, for asking for a sign-in code | 60 | 30 |
| Address, for signing in | 60 | 30 |
| Address, for signing in as admin | 10 | 10 |
| Account, for everything after signing in | 120 | 60 |

- The limits per address are generous, because an office or a phone network can share one. `IP_LIMIT_PER_MINUTE` and `SIGN_IN_LIMIT_PER_MINUTE` change them. An IPv6 address counts as its /64 network, because one customer has all of it.
- The limit per account is twice what the page asks while it waits for a payment, so two open tabs are fine.
- Redis holds the counts, so all api instances share them. If Redis doesn't answer within 100 ms, each instance counts in its own memory and tries Redis again once a second. With two instances, someone can then send up to twice as much.
- At most 5 sign-in codes an hour go to one email address. Postgres counts these, so they hold without Redis too.
- Stripe's webhooks and the health checks are not limited.

**The limit on requests in progress** is per api instance: 40 run, twice the size of the booking pool, and 40 more wait for up to a second. Everyone else gets 429 at once. Checkout has its own 40, because it waits for Stripe, and a slow Stripe must not stop people from holding seats.

**In the browser**, a 429 is not an error at first. The page waits as long as `Retry-After` says plus up to half a second, and sends the same request with the same idempotency key. After 15 seconds it tells the visitor. The waiting page keeps asking and keeps the place.

**Stopping an instance** loses no requests. It finishes those in progress for up to 10 seconds, and nginx sends new ones to the other instance as soon as this one refuses them. Other load balancers go by a health check and need time to notice. For those, `SHUTDOWN_DELAY` keeps the instance working for a while after the signal to stop, and only `/healthz` answers 503.

## Admin page

`/admin` lists the events by day, `/admin/new` creates one, and `/admin/events/{id}` shows its queue and sales and changes the admission rate. Its code is a separate file that shoppers don't load.

- There is one admin. The name and a bcrypt hash of the password come from the configuration. Without a hash nobody can sign in.
- The session is a signed cookie like the shoppers' one, but it lasts 12 hours, is sent only to `/api/admin`, and ends when the password changes. Signing out deletes it from the browser. A copy of it would work until it ends, because the server stores no sessions.
- The browser chooses the id of a new event. If the answer gets lost, sending it again finds the event instead of making a second one.
- An event has at most 5,000 seats. Load tests cover 500, so test a larger one before you rely on it.
- `/admin/events/{id}/gate` scans tickets with the camera, or takes typed codes. Postgres decides who gets in, once per ticket. [ADR 0018](adr/0018-one-scan-per-ticket.md) has the details.
- The page asks for new numbers one second after the last answer. The sales come from Postgres and the queue from Redis, so without Redis the sales are still there. The picture of the hall uses the same live seat map as the shop.
- A new rate is stored in Postgres. The worker reads it at its next run, within 250 ms, and the api instances within 5 seconds.

## Security basics

- Shoppers sign in with a 6-digit code by email. It works once, for 10 minutes and 5 attempts, and only its hash is kept. [ADR 0016](adr/0016-sign-in-with-an-email-code.md) has the details and the limits.
- A ticket's code is a random number and a signature, without personal data. Only the buyer can load it from the api, and the answer may not be stored by caches. [ADR 0017](adr/0017-signed-ticket-codes.md) has the details and the limits.
- Sessions are signed cookies with `HttpOnly`, `Secure` and `SameSite=Lax`. Only Docker Compose turns `Secure` off, because localhost has no HTTPS. Changing requests also go through Go's `http.CrossOriginProtection`.
- nginx sends a Content-Security-Policy. Pages run only our own scripts and Stripe's, and no other website can show them in a frame. The rules for Stripe come from its documentation, and a payment with a test card in Stripe's real card form worked with them. A card that asks for 3D Secure was not tried there.
- Answers of the api are not stored by caches, except posters.
- CI looks for known security holes in our libraries, and for secrets in the git history.
- Card details go from the browser to Stripe and never reach our server.
- Webhook signatures are checked against the raw body. Requests larger than 64 KB are rejected.
- The client IP is the last entry of `X-Forwarded-For`, which our own load balancer sets. The api must not be reachable without one.
- Stripe keys exist only in a local `.env`. The process refuses to start if the key doesn't begin with `sk_test_` or `rk_test_`.

## Observability

`make up OBSERVE=1` adds Jaeger, Prometheus and Grafana to the local system. It works with `make up-stripe` and the load tests too. Without it the services send no traces and serve no metrics.

- **Logs:** JSON through `log/slog`, with the request id, and the trace id if the request is traced. Never emails, tokens or client secrets.
- **Traces:** OpenTelemetry to Jaeger. One trace covers a request with its SQL, its Redis commands and its calls to Stripe. Each webhook and each step of a payment in the worker is a trace of its own. All of a purchase has `seatgate.payment_id` or `seatgate.hold_id`, so searching for it finds the parts.
- **Metrics:** the OpenTelemetry metrics SDK with a Prometheus endpoint on its own port, set by `METRICS_ADDR`. nginx doesn't pass it on, and it must not be public.

What is left out on purpose:

- SQL appears without its values, and Redis commands without their keys, because those have user ids and addresses in them.
- A trace id that a visitor sends is ignored.
- Queries of the background loops start no traces, because there are many every second.
- Health checks and live seat maps are neither traced nor timed.
- `TRACE_RATIO` keeps a share of the traces. Load tests keep 5%.

**The api measures the queue and the backlog, not the worker.** They must not disappear when the worker does. Every api instance reads them from Postgres and Redis when Prometheus asks, over a connection of its own, and reports the same numbers. So alerts use the maximum over the instances.

| Alert | Fires when |
| --- | --- |
| `QueueStuck` | For 90 seconds, fewer than half as many people get in as the rate says, while people wait and seats remain |
| `QueueLong` | More than 5,000 people wait for 2 minutes |
| `BookingErrors` | More than 1% of the booking requests fail for 1 minute. A 409 for a taken seat or a 429 is not an error. |
| `HoldsNotSwept` | An expired hold waits more than 5 seconds for the sweeper |
| `PaymentsStuck` | A payment has been waiting for the worker for more than 120 seconds |
| `CaptureRefused` | A booking was undone because the money could not be taken |
| `AuditViolation` | The hourly audit found anything |
| `DatabaseDown` | No api instance gets an answer from Postgres, or from Redis, for 30 seconds. The other alerts are blind then. |
| `ApiDown` | No api instance answers Prometheus for 30 seconds |

The rules are in `deploy/prometheus/alerts.yml`. Prometheus shows alerts on its page and Grafana counts them. Nobody gets a message, because there is no Alertmanager.

Two rules differ from the first plan:

- The plan said "the queue is not shrinking". A healthy queue also grows while more people join than the rate lets in, so that would be a false alarm at the start of every big sale. And without a worker, everyone who joins still lets one person in, so "nobody gets in" would miss it. Half of the rate separates the two cases.
- The plan measured payments from their due time. A payment that fails again and again gets a new due time at every attempt, so it would never look late. Now the time counts from when the work came up.

## Where it runs

| Place | Purpose | Cost |
| --- | --- | --- |
| Docker Compose on a laptop | Development, the failure demo, the video, real Stripe sandbox payments | None |
| GitHub Actions | Tests on each push, and a load test anyone can re-run | Free, because the repository is public |

Nothing runs on AWS. The [Terraform for it](../deploy/terraform/README.md) exists and is checked without an account, but was never applied. [ADR 0013](adr/0013-hosting-without-extra-cost.md) says why.
