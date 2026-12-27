# seatgate

Reserved-seat ticketing in Go with a virtual waiting room, expiring seat holds and idempotent Stripe test payments. Load tested with k6 to show zero oversold seats under a traffic spike.

**Status:** in progress. What runs today is the database schema and the seat map endpoint. The [work plan](docs/WORK_PLAN.md) lists what comes next, and the [design](docs/README.md) is written down in full.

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

After changing SQL in `api/db/`, run `make generate`.
