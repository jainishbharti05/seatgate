# Running SeatGate

`make up seed` starts everything on your machine, see the [README](../README.md#run-it). This page has the rest. `make` lists all commands.

| Address | What is there |
| --- | --- |
| <http://localhost:8080> | The shop |
| <http://localhost:8080/admin> | The admin pages, name `admin`, password `seatgate` |
| <http://localhost:8025> | The local mailbox, with sign-in codes and tickets |
| <http://localhost:3000> | Grafana, only with `OBSERVE=1` |
| <http://localhost:9090/alerts> | Prometheus and its alerts, only with `OBSERVE=1` |
| <http://localhost:16686> | Traces in Jaeger, only with `OBSERVE=1` |

All of them are reachable only from your own machine, which is why the admin password can be public.

**Sample data.** `make seed` adds invented films, concerts and other shows in three cities, and a [demo event with 500 seats](http://localhost:8080/events/00000000-0000-4000-8000-000000000001). Run it again on another day to fill the days that follow.

**Start and stop.** `make up OBSERVE=1` adds the dashboard, alerts and traces. `make down` stops everything and keeps the data. `make logs` follows the logs, and `make psql` opens the database.

**Scan a ticket.** On an event's admin page, "Scan tickets at the entrance" opens the gate. Hold a ticket on your phone in front of the computer's camera, or type its code. Browsers allow the camera only on localhost and HTTPS.

## Pay in the real Stripe sandbox

1. Copy [`.env.example`](../.env.example) to `.env` and put in the two [sandbox keys](https://dashboard.stripe.com/test/apikeys), `STRIPE_SECRET_KEY` and `VITE_STRIPE_PUBLISHABLE_KEY`. `.env.example` also says how to set another admin password.
2. Run `make up-stripe seed`. It also runs the Stripe CLI in Docker, which passes the webhooks on.
3. Pay with card 4242 4242 4242 4242, any future date and any CVC. The payment shows up in the [Stripe dashboard](https://dashboard.stripe.com/test/payments).

`make up` switches back. Each keeps its own data.

## Show real movies

`make import-movies` copies up to 12 films that are in Indian cinemas now from [TMDB](https://www.themoviedb.org), with their posters. Cinemas, times and prices stay invented. Without a token the sample films are all there is, and nothing else changes.

1. Create a free TMDB account and ask for an API key under [Settings, API](https://www.themoviedb.org/settings/api). It is free for non-commercial use.
2. Put the **API Read Access Token** into `.env` as `TMDB_READ_TOKEN`. It is the long one that starts with `eyJ`, not the shorter API Key. If there is no `.env` yet, copy `.env.example`.
3. Run `make up import-movies`. Run `make import-movies` again on another day for new films and the showtimes of the days that follow.

The films and posters are only in your own database, never in this repository. The worker deletes them when they have not been refreshed for 170 days, because TMDB allows six months.

This product uses the TMDB API but is not endorsed or certified by TMDB.
