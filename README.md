# seatgate

Reserved-seat ticketing in Go with a virtual waiting room, expiring seat holds and idempotent Stripe test payments. Load tested with k6 to show zero oversold seats under a traffic spike.

**Status:** in progress. What runs today is the seat map endpoint, and the code that holds seats, releases them and expires them. Holds have no HTTP endpoint yet, because that needs sign-in, which comes next. The [work plan](docs/WORK_PLAN.md) lists what comes next, and the [design](docs/README.md) is written down in full.

## Run it

You need Docker, make and git.

```bash
make up seed
curl http://localhost:8080/api/events/00000000-0000-4000-8000-000000000001/seats
```

`make down` stops everything. Run `make` to see the other commands.

## Work on it

You also need Go 1.27.5 or newer.

```bash
make hooks   # once per clone: refuse commits that contain secrets
make test    # starts its own Postgres in Docker
make lint
```

`make test-holds` is the proof that a seat never has two owners. It lets 500 users ask for the same seat at once, then has 300 users hold, buy, cancel and abandon seats for 20 seconds. The same load also runs against a version that is broken on purpose, and must catch it overselling.

After changing SQL in `api/db/`, run `make generate`.
