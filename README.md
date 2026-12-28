# seatgate

Reserved-seat ticketing in Go with a virtual waiting room, expiring seat holds and idempotent Stripe test payments. Load tested with k6 to show zero oversold seats under a traffic spike.

**Status:** in progress. What runs today is a complete purchase in the browser: sign in with an email, hold seats against a timer, pay with a test card and get a confirmed booking. In load tests, 2,000 shoppers competed for 500 seats and [no seat was sold twice](docs/LOAD_TESTS.md). When too many people come at once, they [wait in line](docs/WAITING_ROOM.md) and are let in at a set rate. The seat map shows within a quarter of a second what others take. People and addresses that ask too often are told to wait. An admin page creates events, sets the rate and shows the queue and the sales. The same crowd sent against Redis locks instead shows [why Postgres owns the seats](docs/LOAD_TESTS.md#day-12-postgres-holds-or-redis-locks): without a final check in Postgres, up to 400 of 500 seats were sold twice. Traces, metrics and [alerts](docs/ARCHITECTURE.md#observability) show how it is doing. The [work plan](docs/WORK_PLAN.md) lists what comes next, and the [design](docs/README.md) is written down in full.

## Run it

You need Docker, make and git.

```bash
make up seed
```

Then open <http://localhost:8080/events/00000000-0000-4000-8000-000000000001>. Open it in a second browser too, and hold a seat in one of them.

The admin page is at <http://localhost:8080/admin>. The name is `admin` and the password is `seatgate`. This works because everything here is reachable only from your own machine. `.env.example` says how to set another one for `make up-stripe`.

`make up OBSERVE=1` also starts a [dashboard](http://localhost:3000), [alerts](http://localhost:9090/alerts) and [traces](http://localhost:16686). It needs ports 3000, 9090 and 16686. `make up` without it stops them again.

Sign-in asks for an email and nothing else, so **anyone can sign in as anyone**. That is fine for a demo with test payments and [nothing more](docs/adr/0014-email-only-sign-in.md).

Payments go to `fakepay`, a small stand-in for Stripe, so you need no Stripe account. To pay in the real Stripe sandbox:

1. Copy `.env.example` to `.env` and put in the two [sandbox keys](https://dashboard.stripe.com/test/apikeys), `STRIPE_SECRET_KEY` and `VITE_STRIPE_PUBLISHABLE_KEY`.
2. Run `make up-stripe seed`. It also runs the Stripe CLI in Docker, which passes the webhooks on.
3. Pay with card 4242 4242 4242 4242, any future date and any CVC. The payment shows up as succeeded in the [Stripe dashboard](https://dashboard.stripe.com/test/payments).

`make up` switches back. Each keeps its own data.

`make down` stops everything. Run `make` to see the other commands.

## Work on it

You also need Go 1.27.5 or newer for the API, and Node 22.12 or newer for the web app.

```bash
make hooks   # once per clone: refuse commits that contain secrets
make test    # starts its own Postgres in Docker
make lint
```

`make test-holds` is the proof that a seat never has two owners. It lets 500 users ask for the same seat at once, then has 300 users hold, buy, cancel and abandon seats for 20 seconds. The same load also runs against a version that is broken on purpose, and must catch it overselling.

`make test-waitroom` is the proof that the line is fair and can't be skipped. Four workers together keep to one admission rate, and when Redis loses everything, people come back in random order and still get their old places.

`make test-payments` is the proof that one purchase gives one booking and one charge. It delivers Stripe's webhooks twice, out of order or never, makes Stripe fail at each step, and lets the hold end at the worst moment. `make test-crash` goes further and kills the api and the worker at every step of a payment, then starts new ones and checks the same.

Both use `fakepay`. `make test-stripe` makes the same calls to `fakepay` and to the real Stripe sandbox and expects the same answers.

`make test-browser` buys seats through the running system. For the seat map, it opens two real browsers and checks that a seat held in one is refused in the other, and is free again when the timer ends. It also measures how long another browser takes to show a held seat, and fails above half a second. The first run downloads a Chromium.

`make load-spike` sends 1,000 shoppers for 500 seats at once, through nginx and two api instances. Afterwards it compares what each of them was told with Postgres and `fakepay`, and prints latencies. It takes about 2 minutes, needs only Docker and uses a database of its own. `make up` brings yours back.

`make load-sale` sends the same crowd, but the event has a lobby and lets in 1,500 people a minute, so everyone waits in line. It also checks that nobody was let in faster than that. It takes about 2 to 4 minutes.

`make load-limits` sends far too many requests from one account and one address, and checks that they get 429 with `Retry-After` while others can still buy. It also pauses Postgres and stops Redis. It takes about a minute.

`make load-compare` answers why Postgres owns the seats and not a lock in Redis. It sends the same crowd against both designs, normally, with slow payments and with a Redis restart. It takes about 20 minutes. Run `make down` first.

`make demo-failure` kills an api instance, the worker and Redis during a sale and blocks the payment webhooks for a minute. It then shows how fast the line moved on each time, and that no seat was sold twice. It takes about 6 minutes.

The load tests can also run on GitHub: Actions, "Load test", "Run workflow".

`make up OBSERVE=1 check-alert` holds a seat and shows its trace, then stops the worker while people wait and checks that an alert fires. It takes 2 to 5 minutes. `make load-sale OBSERVE=1` shows a whole sale on the dashboard.

`make test-terraform` checks the [AWS setup](deploy/terraform/README.md). It was never applied, so SeatGate has not run on AWS.

`make web` serves the web app on localhost:5173 and reloads it as you edit.

After changing SQL in `api/db/`, run `make generate`.
