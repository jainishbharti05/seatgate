# Work plan

Week 1 is 7 days of 4 hours. Weeks 2 and 3 assume 10 hours each. Every session ends with something that runs and is tested.

The order differs from the feature list. The load test starts on day 6, before the waiting room, because if the seat logic is wrong, that should show in week 1.

## Week 1: 28 hours

| Day | Build | Acceptance check |
| --- | --- | --- |
| **1. Skeleton** | Go module, config, slog, chi, migrations with goose, sqlc, Docker Compose with Postgres and Redis, a seed event with 500 seats, `GET /events/{id}/seats`, CI | `make up seed`, then `curl localhost:8080/api/events/<id>/seats` returns 500 seats. CI is green. |
| **2. Holds** | Create, release and expire holds, the sweeper, the concurrency tests, and the broken version that must fail | `make test-holds`: 500 users and 1 seat give 1 winner. The broken version reports oversold seats. |
| **3. Sign-in and seat map** | Email session, idempotency keys, error format, React seat map with select, hold, timer and cancel | Two browsers: a seat held in one is refused in the other, and is free again when the timer ends. |
| **4. Payment core** | `fakepay`, checkout, webhook inbox, confirm, capture and cancel through the payment worker | `make test-payments`: duplicate, missing and out-of-order webhooks each give one booking and one capture. |
| **5. Real Stripe** | Card form with Stripe Elements, sandbox keys, `stripe listen`, crash tests at every step, the hourly audit | Pay with test card 4242 4242 4242 4242 and see the booking confirmed and the payment captured in the Stripe dashboard. `make test-crash` passes. |
| **6. First load test** | nginx with 2 api instances, the k6 `spike` scenario, the audit check script, tune pools | `make load-spike` prints zero oversold seats and p95 numbers |
| **7. Waiting room core** | Lua scripts, join and poll, admission worker, tokens checked on holds, queue tickets | `make test-waitroom`: the rate holds with 4 workers, and order survives wiping Redis |

End of week 1: a complete purchase works, including real sandbox payments, and the main claim has been tested under load.

## Week 2: 10 hours

| Session | Build | Acceptance check |
| --- | --- | --- |
| **8** (3 h) | Static waiting page, live seat map over server-sent events | `make load-sale` queues people and still sells every seat once. A second browser sees a held seat within half a second. |
| **9** (2 h) | Rate limits with the in-memory fallback, request cap, 429 handling in the browser | `make load-limits` shows 429 with `Retry-After`. With Redis stopped, a person who has a token can still buy. |
| **10** (3 h) | Admin: sign in, create an event from sections, rows and prices, change the rate, watch queue and sales | Create an event in the browser, raise the rate and see admissions speed up within 5 seconds |
| **11** (2 h) | Traces, metrics, Prometheus alerts | `make up OBSERVE=1 check-alert`: one hold request shows as one trace with its SQL. Stopping the worker fires the queue alert. |

## Week 3: 10 hours

| Session | Build | Acceptance check |
| --- | --- | --- |
| **12** (2.5 h) | The Redis-lock versions and the three comparison runs | `make load-compare` prints a table for runs A, B and C |
| **13** (2 h) | The failure demo script, and the load test workflow in GitHub Actions | `make demo-failure` ends with empty audits. The workflow uploads its results. |
| **14** (3.5 h) | Terraform for AWS, written but never applied. The AWS session is [dropped](adr/0013-hosting-without-extra-cost.md). | `make test-terraform` passes without an AWS account |
| **15** (2 h) | README with diagram and numbers, 3-minute video | Someone else can clone, run `make up seed` and buy a seat in under 10 minutes |

## Second phase

After day 15, a new design and the features people know from ticket sites, in nine steps with one pull request each: titles and venues above the events, the new look with a home page, films from TMDB, codes by email for signing in, orders with QR tickets, scanning at the entrance, seats side by side with a limit per person, canceling with a refund, and measuring everything again. Records 0015 to 0020 in [adr/](adr/README.md) have the decisions.

## Is it realistic?

Written before day 1.

It fits only if nothing slips, while learning Go at the same time. Some slipping is likely. Day 2 and day 4 are the hardest.

If a day runs over, move the work into the next one and cut from the end, in this order:

1. Admin styling
2. Live charts for queue and sales. Plain numbers stay.
3. Trace dashboards
4. The AWS session. Dropped on day 14 to avoid any cost.

Never cut: the concurrency tests, the load test, the failure demo.

