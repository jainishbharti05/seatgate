# seatgate

Reserved-seat ticketing in Go with a virtual waiting room, expiring seat holds and idempotent Stripe test payments. Load tested with k6 to show zero oversold seats under a traffic spike.

**Status:** in progress. What runs today is a seat map in the browser, where you sign in with an email, hold seats against a timer and release them. Payment comes next. The [work plan](docs/WORK_PLAN.md) lists what comes next, and the [design](docs/README.md) is written down in full.

## Run it

You need Docker, make and git.

```bash
make up seed
```

Then open <http://localhost:8080/events/00000000-0000-4000-8000-000000000001>. Open it in a second browser too, and hold a seat in one of them.

Sign-in asks for an email and nothing else, so **anyone can sign in as anyone**. That is fine for a demo with test payments and [nothing more](docs/adr/0014-email-only-sign-in.md).

`make down` stops everything. Run `make` to see the other commands.

## Work on it

You also need Go 1.27.5 or newer for the API, and Node 22.12 or newer for the web app.

```bash
make hooks   # once per clone: refuse commits that contain secrets
make test    # starts its own Postgres in Docker
make lint
```

`make test-holds` is the proof that a seat never has two owners. It lets 500 users ask for the same seat at once, then has 300 users hold, buy, cancel and abandon seats for 20 seconds. The same load also runs against a version that is broken on purpose, and must catch it overselling.

`make test-browser` opens two real browsers against the running system and checks that a seat held in one is refused in the other, and is free again when the timer ends. The first run downloads a Chromium.

`make web` serves the web app on localhost:5173 and reloads it as you edit.

After changing SQL in `api/db/`, run `make generate`.
