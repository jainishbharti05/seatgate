# Contributing

Bug reports and questions are welcome as [issues](https://github.com/jainishbharti05/seatgate/issues). Please open one before you build something larger, because some things are left out [on purpose](README.md#limits).

## Set up

You need Docker, make, Go 1.27.5 or newer for the API, and Node 22.12 or newer for the web app.

```bash
make hooks     # once per clone: refuse commits that contain secrets
make up seed   # start everything on localhost:8080
make web       # the web app on localhost:5173, reloads as you edit
```

After changing Go code, run `make up` again. After changing SQL in `api/db/`, run `make generate` first. [REPO_LAYOUT.md](docs/REPO_LAYOUT.md) explains the folders and the Go choices.

## Before a pull request

```bash
make lint lint-web    # formatting, types, common mistakes, generated code
make test test-web    # starts its own Postgres and Redis in Docker
make test-browser     # needs `make up`
```

CI runs these and more. A change to holds, payments or the waiting room also needs the load test or Go test that covers it, see the list in [TESTING.md](docs/TESTING.md#commands).

Branch from `main`, and keep to one subject per pull request.

## Rules in the code

- Postgres alone decides who owns a seat. Redis may slow a sale down, but losing it must never cause a wrong one.
- Money is a whole number of cents, never a float.
- A test for a race runs on a real Postgres. The most important ones must also catch a version that is broken on purpose.
- A decision that was hard to make gets a short [decision record](docs/adr/README.md).
- Keys and passwords stay in `.env`, which git ignores. Only Stripe test keys work.
