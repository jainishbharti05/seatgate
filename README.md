# SeatGate

[![CI](https://github.com/jainishbharti05/seatgate/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/jainishbharti05/seatgate/actions/workflows/ci.yml)
[![Go version](https://img.shields.io/github/go-mod/go-version/jainishbharti05/seatgate?filename=api%2Fgo.mod)](api/go.mod)
[![MIT license](https://img.shields.io/github/license/jainishbharti05/seatgate)](LICENSE)

A ticket shop for reserved seats, written in Go, that stays correct when thousands of people want the same seats. In load tests, 2,000 shoppers compete for 500 seats and **no seat is sold twice**.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/home-dark.png">
  <img src="docs/images/home-light.png" alt="The home page: a night train drawn with theatre seats, and below it what is on sale in Mumbai">
</picture>

[Features](#features) · [Results](#results) · [How it works](#how-it-works) · [Run it](#run-it) · [Tests](#tests) · [Documentation](#documentation) · [Limits](#limits)

There is no live site, but `make up seed` starts all of it on your machine, with nothing to pay and no account to make.

## Features

**For buyers**

- Find a show by city, day, category, language or price, in light or dark mode
- Choose seats on a live map, or say how many and get seats side by side
- Sign in with a code from an email, without a password
- Hold seats for 5 minutes, pay, and get a QR ticket for each seat on the page and by email
- Cancel an order until 24 hours before the start and get the money back
- Wait in a fair line when a big sale starts

**For organizers**

- Create events with a preview of the hall
- Watch the queue and the sales live, and change how many people get in per minute
- Scan tickets at the entrance with a camera. Each ticket works once.

![Ana holds two seats, and they turn taken on Ben's screen at the same moment](docs/images/hold.gif)

*Ana and Ben chose the same two seats. Ana holds them first, and Ben is told at once.*

**[Watch the whole demo](docs/seatgate-demo.mp4)**, about 3 minutes, with captions and no sound. It goes from choosing a show to the entrance, and ends with a sale during which four parts of the system fail.

| Choosing seats | Tickets |
| --- | --- |
| ![Seat map with two chosen seats and the order next to it](docs/images/seats.png) | ![A ticket with a QR code](docs/images/tickets.png) |
| **Admin page of an event** | **The gate** |
| ![Admin page of an event, with the hall, the sales and the waiting room](docs/images/admin.png) | ![The gate shows a large green panel: let in](docs/images/gate.png) |

## Results

2,000 shoppers want 500 seats and all arrive within 10 seconds. In the first run everyone may buy at once. In the second they wait in line, and 1,500 people a minute are let in.

| | No waiting room | Waiting room |
| --- | --- | --- |
| Seats sold twice | **0** | **0** |
| Seats sold | 500 | 500 |
| Requests that failed on our side | 0 of 10,263 | 0 of 63,758 |
| Hold seats, p50 / p95 | 2.8 / 17 ms | 3.0 / 8.3 ms |
| Load the seat map, p50 / p95 | 3.3 / 14 ms | 2.9 / 9.7 ms |
| Held seat shown to others, p95 | 245 ms | 248 ms |

One run each on 2026-12-28, commit 64c36c8. The design and parts of the code have changed since. One Linux machine with 4 CPUs and 16 GB ran everything, including k6. **Without the waiting room, the latency depends a lot on the machine:** two runs on GitHub, also with 4 CPUs, gave 84 and 160 ms for the p95 of a hold, and 517 and 720 ms for the seat map. With it, a run there gave 11 and 17 ms.

The test doesn't ask the database whether it worked. Each shopper writes down what the site told them, and a separate program compares those notes with Postgres and with the money at the payment provider.

**When parts fail during a sale.** `make demo-failure` kills an api instance, blocks all payment webhooks for a minute, kills the worker and kills Redis. In two runs, all 500 seats were sold, none twice, and each part worked again at most 1.2 seconds after its repair.

**When people cancel.** 2,000 shoppers canceled 207 bookings, and 195 of those seats were sold again. No seat had two owners at once, and each refund was paid once.

**Why Postgres owns the seats, and not a lock in Redis.** The same crowd against three designs:

| Seats sold twice, of 500 | Normal | Slow payments | Slow payments and a Redis restart |
| --- | --- | --- | --- |
| Postgres holds (this project) | 0 | 0 | 0 |
| Redis locks, checked by Postgres at the end | 0 | 0 | 0 |
| Redis locks only | 0 | **188** | **414** |

The middle design is safe but finds out late: up to 232 people had their card accepted and then got no seats. Their money was never taken. Redis does refuse taken seats about 20 times faster, which this system doesn't need yet.

[LOAD_TESTS.md](docs/LOAD_TESTS.md) has every run and its conditions.

## How it works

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

1. **Hold.** Holding seats inserts one row per seat in Postgres. A partial unique index allows one live row per seat, whether it is held, being paid for or sold. The next buyer clears an expired hold in the same transaction, so a late cleanup job never blocks a sale.
2. **Pay.** The card is authorized, then the seats are booked, and only then is the money taken. If the hold ended in the meantime, the authorization is canceled and nobody needs a refund. Repeated requests and webhooks change nothing. If a webhook never comes, the worker asks Stripe.
3. **Wait.** Above a set rate, people wait in line. Everyone who comes before the sale opens gets a random place, so a fast script gains nothing. After that it is first come, first served. Being let in means getting a signed token that is valid for 10 minutes.
4. **Watch.** Each api instance reads the seats from Postgres every 250 ms and sends the changes to all open pages. The load on Postgres is the same for 10 viewers and for 10,000.
5. **Get in.** Each ticket is a random number and a signature. The first scan marks it as used in one conditional `UPDATE`, so if two gates scan it at the same moment, one person gets in.
6. **Cancel.** One transaction frees the seats and ends the tickets, and the worker then sends the refund. The seats are on sale again at once.

Redis only keeps the line and counts requests. If it is gone, nobody new gets in, but people who are in can still buy.

### Built with

| Part | Tools |
| --- | --- |
| API and worker | Go, chi, pgx, sqlc, goose, `log/slog` |
| Data | Postgres 18, Redis 8 |
| Web app | React, TypeScript, Vite, CSS modules |
| Payments | Stripe in test mode, and `fakepay`, a small stand-in for it |
| Tests | Go with testcontainers and the race detector, Playwright, Vitest, k6 |
| Watching it | OpenTelemetry, Prometheus, Grafana, Jaeger |
| Running it | Docker Compose, nginx, GitHub Actions. Terraform for AWS, never applied. |

## Run it

You need Docker, make and git. The first start takes a few minutes, mostly for downloads.

```bash
git clone https://github.com/jainishbharti05/seatgate.git
cd seatgate
make up seed
```

1. Open <http://localhost:8080> and choose a show and a time, or go straight to the [demo event with 500 seats](http://localhost:8080/events/00000000-0000-4000-8000-000000000001).
2. Choose seats and enter any email address, even an invented one. No real email is sent: the 6-digit code arrives in the [local mailbox](http://localhost:8025).
3. Pay. The money goes to `fakepay`, so you need no card. Your tickets are then under "Your tickets" and in the mailbox.
4. Open the same event in a second browser and watch seats become taken.

The [admin pages](http://localhost:8080/admin) take the name `admin` and the password `seatgate`. `make down` stops everything and keeps the data, and `make` lists all commands.

[RUNNING.md](docs/RUNNING.md) explains the rest: paying in the real Stripe sandbox, showing real movies from TMDB, scanning tickets, and the dashboard with its alerts and traces.

## Tests

Each claim above has a command that checks it. These are the main ones, and [TESTING.md](docs/TESTING.md#commands) has all of them, with how each test could be fooled.

| Command | What it shows | Takes or needs |
| --- | --- | --- |
| `make load-spike` | 1,000 shoppers want 500 seats at once, through nginx and two api instances | 2 minutes |
| `make load-sale` | The same crowd waits in line, and nobody gets in faster than the rate allows | 2 to 4 minutes |
| `make demo-failure` | Four parts fail during a sale | 6 minutes |
| `make test-holds` | One seat never has two owners. The same test must catch a version that is broken on purpose. | Go |
| `make test-payments` | Webhooks sent twice, out of order or never still give one booking and one charge | Go |
| `make test-crash` | The same when the api and the worker are killed at every step of a payment | Go |
| `make test-browser` | People buy, wait, lose seats and get their tickets scanned in real browsers | 5 minutes, Node, and `make up` first |

CI runs these on each pull request, the load tests with a smaller crowd. The larger ones can be started on GitHub too: Actions, "Load test", "Run workflow".

## Documentation

| Document | What is in it |
| --- | --- |
| [ARCHITECTURE.md](docs/ARCHITECTURE.md) | The parts, how a purchase flows, rate limits, security, alerts |
| [DATA_MODEL.md](docs/DATA_MODEL.md) | The tables, the exact SQL and why it is safe |
| [WAITING_ROOM.md](docs/WAITING_ROOM.md) | The line, how fast people get in, and what a Redis restart does |
| [FAILURE_MODES.md](docs/FAILURE_MODES.md) | What happens when each part breaks |
| [Decision records](docs/adr/README.md) | 20 decisions and what else was considered |
| [openapi.yaml](docs/openapi.yaml) | The HTTP API |
| [REPO_LAYOUT.md](docs/REPO_LAYOUT.md) | Folders, Go packages and the Go choices |

```text
api/        the Go service: api, worker, migrations and SQL
web/        the React app, the static waiting page and the browser tests
loadtest/   k6 scripts
deploy/     Docker Compose, nginx, Prometheus, Grafana, Terraform
docs/       design, decisions and measurements
```

## Limits

- **It isn't ready for real customers.** It takes test payments only and never ran on a server. [PRODUCTION.md](docs/PRODUCTION.md) lists what is missing.
- **It doesn't stop a determined bot.** One account has one place in line, but every email address makes an account, so 100 addresses get 100 places and ten seats each. The limits per address only slow that down.
- **Emails stay on your machine.** Whoever can open the local mailbox can sign in as anyone. The settings for a real mail service exist but were never tried.
- **All numbers come from one machine at a time**, which also ran the shoppers. The shoppers share one address, so the rate limits per address are raised for these runs, and they sign in without a code.
- **Three things were never tried for real:** the gate with a real camera (the tests play a film of a ticket), the import from the real TMDB, and a refund in the Stripe sandbox after canceling.
- **Not built:** an editor for seat maps, resale, native apps and more than one region.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) says how to set up the project and what to run before a pull request. Please report security problems [in private](SECURITY.md).

[MIT license](LICENSE). Films and posters from the optional import come from TMDB. This product uses the TMDB API but is not endorsed or certified by TMDB.
