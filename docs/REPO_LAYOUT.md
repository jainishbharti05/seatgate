# Repository layout

A `Makefile` at the top makes each acceptance check one command.

```text
seatgate/
  README.md, CONTRIBUTING.md, SECURITY.md
  Makefile
  .env.example
  .gitignore
  .github/workflows/      ci.yml (tests), loadtest.yml (started by hand)
  .github/pull_request_template.md
  .github/dependabot.yml  a pull request with library updates once a month
  .githooks/              pre-commit secret scan, turned on with `make hooks`
  api/
    go.mod                module github.com/jainishbharti05/seatgate/api
    Dockerfile
    sqlc.yaml
    cmd/
      seatgate/           main.go: "api", "worker", "migrate" and "import-movies" commands
      fakepay/            runs the Stripe-shaped test server
      loadtest/           creates the event for a load test, keeps the live seat maps open, records the failure demo and checks the results
      lockbench/          steps of `make load-compare`, build tag "lockbench"
    internal/
      fakepay/            that server, which the Go tests also use directly
      idempotency/        runs a request once per key and replays its result
      testdb/             starts Postgres, Redis and a mail server in containers for tests
      config/             reads and checks environment variables
      httpapi/            chi router, handlers, middleware, error format
      auth/               sign-in codes, session cookies of shoppers and the admin
      email/              keeps emails in Postgres until the mail server has them
      title/              films, concerts and other titles, with their venues and showtimes
      movies/             copies films from TMDB and invents showtimes for them
      event/              events (one showtime each), sections, seats, admission rate, sales numbers
      hold/               create, release and expire holds
      booking/            reads what someone has bought, and writes the email with the tickets
      ticket/             the signed code on a ticket, as text and as a QR code
      gate/               scans tickets at the entrance, each one once
      payment/            checkout, confirm, capture, cancel, webhook inbox, audit
      waitroom/           Lua scripts, tickets, admission tokens
      seatmap/            snapshot loop and server-sent events
      ratelimit/          Redis limiter with in-memory fallback
      worker/             runs the background loops
      telemetry/          sends traces, serves metrics, puts trace ids into logs
      monitor/            measures the queues and how far the worker is behind
      testotel/           records traces and metrics in tests
      store/              sqlc output and transaction helper
      lockbench/          Redis-lock versions, build tag "lockbench"
    db/
      seed.sql            sample titles, venues and showtimes, and the demo event
      migrations/         goose SQL files
      queries/            SQL that sqlc reads
  web/                    React, TypeScript, Vite. The waiting page is wait.html, without React.
    src/
      app/                starts the app, and which page belongs to an address
      features/           one folder for each thing people do: browse, title, booking, orders,
                          account, waiting, admin. Pages, their parts and their hooks are together.
      components/         parts that several features use
      api/                requests to our api, and the types of what it answers
      lib/                small functions about money, time and text, and shared hooks
      pictures/           the drawings, and how they and other things are painted as theatre seats
      theme/              light and dark mode
      styles/             colours and what every page needs. The rest is in a .module.css file
                          next to its component.
    e2e/                  Playwright tests against the running system
  loadtest/               k6 scripts, run.sh, compare.sh and break.sh, which breaks things for `make demo-failure`
  deploy/
    compose.yaml          two api instances, worker, nginx, Postgres, Redis, a mail server, fakepay
    compose.stripe.yaml   added by `make up-stripe`: the Stripe sandbox instead of fakepay
    compose.load.yaml     added by the `make load-...` commands: k6 and a separate database
    compose.compare.yaml  added by `make load-compare`: the build with Redis locks
    compose.failure.yaml  added by `make demo-failure`: a switch to refuse webhooks, and the program that watches
    compose.observability.yaml  added by OBSERVE=1: Jaeger, Prometheus, Grafana
    prometheus/           alert rules, their tests, and the check that fires one
    grafana/              the dashboard
    nginx/
    terraform/            the AWS setup, never applied
  docs/                   this folder, and the demo video
```

## Go choices, briefly

- **`internal/`** is enforced by the compiler. Code outside `api/` can't import it, so nothing here becomes a public library by accident.
- **Packages are named after what they do** (`hold`, `payment`), not after layers (`controllers`, `services`). In Go you call `hold.Create`, so the package name is part of the name.
- **Interfaces live with the code that uses them and stay small.** `httpapi` defines the few calls it needs from `hold` and `payment`. This is the reverse of Java, where the implementer declares the interface. In Go a type satisfies an interface without saying so.
- **No dependency injection framework.** `main.go` creates the pools and passes them to constructors.
- **`context.Context` is the first argument** of anything that does I/O. It carries timeouts and cancellation, so when a browser disconnects, its query stops.
- **Errors are returned values.** Known cases such as `hold.ErrSeatTaken` are checked with `errors.Is` and turned into HTTP codes in one place.
- **`go.mod` sits in `api/`**, not at the top, because the Go tools then ignore `web/`.

## `.env.example`

```bash
# Copy to .env. Never commit .env.
DATABASE_URL=postgres://seatgate:seatgate@localhost:5432/seatgate?sslmode=disable
REDIS_URL=redis://localhost:6379/0

# Each: openssl rand -base64 32
SESSION_KEY=
TOKEN_KEY=
TICKET_KEY=

SMTP_ADDR=localhost:1025
# Only for a real mail service
SMTP_USERNAME=
SMTP_PASSWORD=
EMAIL_FROM=
PUBLIC_URL=http://localhost:8080
# Only for load tests
SKIP_SIGN_IN_CODE=

ADMIN_USERNAME=admin
# bcrypt hash in single quotes, never the password itself
ADMIN_PASSWORD_HASH=''

# Sandbox keys only. The server refuses live keys.
STRIPE_SECRET_KEY=sk_test_replace_me
STRIPE_WEBHOOK_SECRET=whsec_replace_me
# Empty means real Stripe sandbox. Set to http://localhost:8090 for fakepay.
STRIPE_API_BASE=

# Public by design, used in the browser
VITE_STRIPE_PUBLISHABLE_KEY=pk_test_replace_me

# The free token for `make import-movies`
TMDB_READ_TOKEN=

OTEL_EXPORTER_OTLP_ENDPOINT=
TRACE_RATIO=
METRICS_ADDR=
SHUTDOWN_DELAY=
```

## Additions to `.gitignore`

The file already in the repository covers Go and `.env`. Add:

```gitignore
# Environment files, except the example
.env.*
!.env.example

# Node
node_modules/
web/dist/
*.tsbuildinfo
npm-debug.log*

# Terraform
.terraform/
*.tfstate
*.tfstate.*
*.tfvars

# Local output
loadtest/results/*.json
.DS_Store
```

A secret scan runs in CI and in a pre-commit hook, because the repository is public and one leaked key is permanent. GitHub push protection is a second net and should be turned on in the repository settings.
