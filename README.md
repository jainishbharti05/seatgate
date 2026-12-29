# seatgate

Reserved-seat ticketing in Go with a virtual waiting room, expiring seat holds and idempotent Stripe test payments. In load tests, 2,000 shoppers compete for 500 seats and no seat is sold twice.

[![Ana holds two seats, and Ben, who had chosen the same two, is told at once](docs/images/video.png)](docs/seatgate-demo.mp4)

**[Watch the video](docs/seatgate-demo.mp4), about 3 minutes.** It has captions and no sound. Two people want the same seats, one of them pays, gets tickets and is let in at the entrance, and the other cancels an order. Then four parts of the system fail during a sale.

People can choose a show, find seats side by side, sign in with a code from an email, pay, get a QR code for each seat, and cancel. There is a waiting room for big sales, an admin page, a page that scans tickets at the entrance, and a light and a dark mode.

## What was measured

2,000 shoppers want 500 seats and all arrive within 10 seconds. In the first run everyone may buy at once. In the second they wait in line and 1,500 people a minute are let in.

| | No waiting room | Waiting room |
| --- | --- | --- |
| Seats sold twice | **0** | **0** |
| Seats sold | 500 | 500 |
| Requests that failed on our side | 0 of 10,263 | 0 of 63,758 |
| Hold seats, p50 / p95 | 2.8 / 17 ms | 3.0 / 8.3 ms |
| Load the seat map, p50 / p95 | 3.3 / 14 ms | 2.9 / 9.7 ms |
| Held seat shown to others, p95 | 245 ms | 248 ms |
| Slowest expired hold ended after | 996 ms | 989 ms |

One run each on 2026-12-28, commit 64c36c8, with all features built. A Linux machine with 4 CPUs and 16 GB ran everything, including k6. **Without the waiting room, the latency depends a lot on the machine:** two runs on GitHub, also with 4 CPUs, gave 84 and 160 ms for the p95 of a hold and 517 and 720 ms for the seat map. With the waiting room, a run there gave 11 ms for a hold and 17 ms for the seat map. The features added since the first version didn't make it slower: old and new code, run in turns on one machine, gave nearly the same numbers.

All shoppers share one address, so the rate limits per address are raised for these runs, and they sign in without a code. They start on the page of the event, so the list of shows is not part of it. `make load-spike SHOPPERS=2000` and `make load-sale SHOPPERS=2000` repeat them, and [LOAD_TESTS.md](docs/LOAD_TESTS.md) has every other run.

The load test doesn't ask the database whether it worked. Each shopper writes down what the site told them, and a separate program compares those notes with Postgres and with the money at the payment provider.

**People cancel, and others buy their seats.** With 4 in 10 buyers canceling a few seconds after they paid, 2,000 shoppers canceled 207 bookings, and 195 of those seats were sold again. No seat had two owners at once, and each refund was paid once. [Details](docs/LOAD_TESTS.md#canceling-seats-that-are-sold-a-second-time)

**Parts failing during a sale.** `make demo-failure` kills an api instance, blocks all payment webhooks for a minute, kills the worker and kills Redis. All 500 seats were sold, none twice, and each part worked again at most 1.1 seconds after its repair. [Details](docs/LOAD_TESTS.md#parts-fail-during-a-sale)

**Why Postgres owns the seats, and not a lock in Redis.** The same crowd against three designs:

| Seats sold twice, of 500 | Normal | Slow payments | Slow payments and a Redis restart |
| --- | --- | --- | --- |
| Postgres holds (this project) | 0 | 0 | 0 |
| Redis locks, checked by Postgres at the end | 0 | 0 | 0 |
| Redis locks only | 0 | **188** | **414** |

The middle design is safe but finds out late: up to 232 people had their card accepted and then got no seats. Their money was never taken. Redis does refuse taken seats about 20 times faster, which this system doesn't need yet. [Details](docs/LOAD_TESTS.md#postgres-holds-or-redis-locks)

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

1. **Hold.** Holding seats inserts one row per seat in Postgres. A partial unique index allows one live row per seat, whether it is held, being paid for or sold. One person can have ten seats per show, and parallel requests can't get around that. A hold lasts 5 minutes. The next buyer clears an expired hold in the same transaction, so a late cleanup job never blocks a sale.
2. **Pay.** The card is authorized, then the seats are booked, and only then is the money taken. If the hold ended in the meantime, the authorization is canceled and nobody needs a refund. Repeated requests and webhooks change nothing. If a webhook never comes, the worker asks Stripe.
3. **Wait.** Above a set rate, people wait in line. Everyone who comes before the sale opens gets a random place, so a fast script gains nothing. After that it is first come, first served. Being let in means getting a signed token that is valid for 10 minutes.
4. **Show the ticket.** Each paid seat gets its own QR code, on the page "Your orders" and by email. The code holds a random number and a signature, and nothing about the person. The tickets are stored in the same transaction that confirms the booking.
5. **Change your mind.** Until 24 hours before the start, an order can be cancelled as a whole. One transaction frees the seats and ends the tickets, and the worker then sends the refund. The seats are on sale again at once.
6. **Get in.** A page scans the code with the camera. The first scan marks the ticket as used in one conditional `UPDATE`, so if two gates scan it at the same moment, one person gets in.
7. **Watch.** Each api instance reads the seats from Postgres every 250 ms and sends the changes to all open pages. The load on Postgres is the same for 10 viewers and for 10,000.

Redis only keeps the line and counts requests. If it is gone, nobody new gets in, but people who are in can still buy.

[ARCHITECTURE.md](docs/ARCHITECTURE.md) has the whole flow, [DATA_MODEL.md](docs/DATA_MODEL.md) the exact SQL and why it is safe, [WAITING_ROOM.md](docs/WAITING_ROOM.md) the line, [FAILURE_MODES.md](docs/FAILURE_MODES.md) what happens when each part breaks, and [openapi.yaml](docs/openapi.yaml) the HTTP API. The 20 [decision records](docs/adr/README.md) say what else was considered.

## Run it

You need Docker, make and git. The first start takes a few minutes, mostly for downloads.

```bash
git clone https://github.com/jainishbharti05/seatgate.git
cd seatgate
make up seed
```

`make seed` adds invented films, concerts and other shows in three cities. Run it again on another day to fill the days that follow. Open <http://localhost:8080>, choose a city, a show and a time, or go straight to the [demo event with 500 seats](http://localhost:8080/events/00000000-0000-4000-8000-000000000001). Choose a seat, or say how many and let the page find them side by side. Enter any email address, even an invented one. No real email is sent: the 6-digit code for signing in arrives in the [local mailbox](http://localhost:8025). Payments go to `fakepay`, a small stand-in for Stripe, so you need no account and no card. Your tickets are then under "Your orders", and in the mailbox. Open the page in a second browser too and watch the seat go dark.

- **Admin page:** <http://localhost:8080/admin>, name `admin`, password `seatgate`. It lists the events by day, creates new ones with a preview of the hall, sets the rate of the waiting room and shows the queue and the sales of each section. "Scan tickets at the entrance" on an event's page opens the gate: hold a ticket on your phone in front of the computer's camera, or type its code. Browsers allow the camera only on localhost and HTTPS. The password is public because everything here is reachable only from your own machine.
- **Dashboard, alerts and traces:** `make up OBSERVE=1` adds [Grafana](http://localhost:3000), [Prometheus](http://localhost:9090/alerts) and [Jaeger](http://localhost:16686).
- **Stop:** `make down` keeps the data. `make` lists all commands.

### Pay in the real Stripe sandbox

1. Copy `.env.example` to `.env` and put in the two [sandbox keys](https://dashboard.stripe.com/test/apikeys), `STRIPE_SECRET_KEY` and `VITE_STRIPE_PUBLISHABLE_KEY`. `.env.example` also says how to set another admin password.
2. Run `make up-stripe seed`. It also runs the Stripe CLI in Docker, which passes the webhooks on.
3. Pay with card 4242 4242 4242 4242, any future date and any CVC. The payment shows up in the [Stripe dashboard](https://dashboard.stripe.com/test/payments).

`make up` switches back. Each keeps its own data.

### Show real movies

`make import-movies` copies up to 12 films that are in Indian cinemas now from [TMDB](https://www.themoviedb.org), with their posters. Cinemas, times and prices stay invented. Without a token the sample films are all there is, and nothing else changes.

1. Create a free TMDB account and ask for an API key under [Settings, API](https://www.themoviedb.org/settings/api). It is free for non-commercial use.
2. Put the **API Read Access Token** into `.env` as `TMDB_READ_TOKEN`. It is the long one that starts with `eyJ`, not the shorter API Key. If there is no `.env` yet, copy `.env.example`.
3. Run `make up import-movies`. Run `make import-movies` again on another day for new films and the showtimes of the days that follow.

The films and posters are only in your own database, never in this repository. The worker deletes them when they have not been refreshed for 170 days, because TMDB allows six months.

This product uses the TMDB API but is not endorsed or certified by TMDB.

## Check the claims

These need Docker, and anything else the last column names.

| Command | What it shows | Takes or needs |
| --- | --- | --- |
| `make load-spike` | 1,000 shoppers want 500 seats at once, through nginx and two api instances | 2 minutes |
| `make load-sale` | The same crowd waits in line, and nobody gets in faster than the rate allows | 2 to 4 minutes |
| `make load-cancel` | 4 in 10 buyers cancel while others wait for their seats. No seat has two owners at once, and each refund is paid once. | 2 minutes |
| `make load-limits` | Someone who asks too often gets 429 with `Retry-After`, and others can still buy, also with Redis stopped | 1 minute |
| `make demo-failure` | Four parts fail during a sale | 6 minutes |
| `make load-compare` | Postgres holds against Redis locks | 20 minutes, `make down` first |
| `make test-holds` | One seat never has two owners. The same test must catch a version that is broken on purpose. Nobody gets more than ten seats either. | Go |
| `make test-payments` | Webhooks sent twice, out of order or never still give one booking and one charge | Go |
| `make test-crash` | The same when the api and the worker are killed at every step of a payment | Go |
| `make test-cancel` | Someone cancels while a gate scans the tickets: they get in or get the money back, never both | Go |
| `make test-gate` | 50 scans of one ticket at the same moment let in one person. The same test must catch a version that is broken on purpose. | Go |
| `make test-waitroom` | Four workers keep to one rate, and the line survives when Redis loses everything | Go |
| `make test-web` | Prices, times, names of seats and addresses of pages in the web app | Node |
| `make test-browser` | People buy, wait, lose seats and get their tickets scanned in real browsers | 5 minutes, Node, and `make up` first |
| `make up OBSERVE=1 check-alert` | An alert fires when the worker stops while people wait | 2 to 5 minutes |
| `make test-stripe` | `fakepay` gives the same answers as the Stripe sandbox | Go and the keys in `.env` |
| `make test-terraform` | The AWS setup is valid. It needs no AWS account. | 1 minute |

The load tests use a database of their own, and `make up` brings yours back. They can also run on GitHub: Actions, "Load test", "Run workflow". [TESTING.md](docs/TESTING.md) says what each test does and how it could be fooled.

## Limits

- **Emails stay on your machine.** The codes for signing in and the tickets go to a local mail server, and whoever can open its mailbox can sign in as anyone. Real emails need a mail service and a domain, and the settings for it are in `.env.example`, see [ADR 0016](docs/adr/0016-sign-in-with-an-email-code.md).
- **It doesn't stop a determined bot.** One account has one place in line, but every email address makes an account, so 100 addresses get 100 places and ten seats each. The limits per address only slow that down.
- **It never ran on AWS.** The [Terraform](deploy/terraform/README.md) is checked without an account and was never applied, because the project should cost nothing. All numbers come from one machine.
- **The gate needs the network, and the admin's password.** Someone who scans can also create events, because there is only one admin account. Without a connection nobody can be checked, see [ADR 0018](docs/adr/0018-one-scan-per-ticket.md).
- **Alerts reach nobody.** They show up in Prometheus and Grafana, but there is no Alertmanager to send a message.
- **Four things were never tried for real:** the gate with a real camera (the tests play a film of a ticket), the import from the real TMDB, and in the Stripe sandbox, a refund after canceling and the card form in dark mode.
- **It isn't ready for real customers.** [PRODUCTION.md](docs/PRODUCTION.md) lists what is missing.
- **Not built:** real payments, an editor for seat maps, resale, native apps and more than one region.

## Work on it

You also need Go 1.27.5 or newer for the API, and Node 22.12 or newer for the web app.

```bash
make hooks   # once per clone: refuse commits that contain secrets
make test    # starts its own Postgres in Docker
make lint       # the API
make lint-web   # the web app
make audit      # known security holes in the libraries
make web     # the web app on localhost:5173, reloads as you edit
```

After changing SQL in `api/db/`, run `make generate`. [REPO_LAYOUT.md](docs/REPO_LAYOUT.md) explains the folders and the Go choices.

[MIT license](LICENSE)
