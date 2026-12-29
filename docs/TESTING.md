# Testing plan

## What must be proven

| Claim | Proof |
| --- | --- |
| No seat is sold twice | Go concurrency tests on real Postgres, k6 totals compared with the database, the failure demo |
| Nobody gets more than ten seats for one show | Requests that race a payment of the same person, on real Postgres |
| One ticket lets in one person | 50 scans at the same moment on real Postgres |
| A canceled seat can be sold again, and the refund is paid once | Churn with people who cancel, a race with the gate, crashes during the refund, and k6 |
| Holds end on time | A test that measures when a seat can be taken again. The limit is 1 second after `expires_at`. |
| Retrying is safe | The same request sent 50 times in parallel, and crashes injected at each step of a payment |
| Order survives a Redis restart | A test that wipes Redis in the middle of a queue |
| It stays fast | Published p95 from k6 |

## Commands

These need Docker, and anything else the last column names. The load tests use a database of their own, and `make up` brings yours back.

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

## Go tests

Integration tests use testcontainers-go to start real Postgres and Redis containers. No database mocks. One container per test package, and each test creates its own event, so tests can run in parallel. Everything runs with `go test -race`.

**Holds**

1. 500 users request the same seat. Exactly one gets it.
2. Users request overlapping groups of seats. Exactly one wins per conflict, and Postgres reports no deadlock.
3. Random churn: hold, release, abandon and pay for 20 seconds. Most buyers cancel their booking soon after. Then every audit query returns nothing, and the fake Stripe has given back exactly the money of the canceled bookings.
4. The same with the sweeper off.
5. An expired hold and a new request arrive together. One owner results.
6. The sweeper and a payment confirmation race for the same hold. Either it is booked or it is expired and the payment cancelled, never both.
7. 50 parallel requests with one idempotency key give one hold and identical responses.
8. Someone asks for 6 more seats in 12 tabs while 6 others of theirs are being paid, 30 times. None gets through. A version that counts first and inserts later must let some through.
9. One person buys in 20 tabs as fast as they can, with real payments, and ends up with exactly ten seats.
10. 60 people buy and cancel 12 seats over and over, each time with two clicks, until canceled seats were sold again 100 times. Nobody gets a seat while someone else was told it is theirs, and each refund is paid once.

**Test the tests.** Test 3 also runs against a deliberately broken version that checks and then inserts, without the index or locks. That run must report oversold seats. If it doesn't, the test is too weak to prove anything. It has three attempts, because two people who both pay for one seat are rare on a slow machine. The test counts two things from what each user was told, not from the database: seats bought by two people, and seats held by two people at the same moment. The second happens far more often in the broken version, so it is the more sensitive check.

Test 10 also runs against a version of canceling that looks at the status without a lock and frees the seats by their ids. All constraints are in place there, and still a second click can take the seat away from its next owner. That run must find a seat with two owners.

**Payments** (`make test-payments`). Webhooks wait in a mailbox until the test delivers them, so each test decides which arrive, how often and in which order.

1. Webhooks sent twice, out of order, and not at all.
2. Declined card, then a good card on the same payment.
3. Authorization that arrives after the hold expired. Nothing is captured.
4. A wrong amount or currency. It is cancelled and an alert is raised.
5. A 500 from Stripe. Stripe [replays stored errors](https://docs.stripe.com/api/idempotent_requests) for the same key, so the worker must read the current state and use a new key.

**Crashes** (`make test-crash`). The api and the worker run as real processes and are ended with `SIGKILL`, which no program can catch. Then a new process has to finish the work.

1. The api dies while it creates the PaymentIntent, before or after Stripe has done it. The browser asks again, and there is still one PaymentIntent.
2. The worker dies in the middle of booking, after booking but before the webhook is marked, and before or after Stripe has done a create, capture, cancel or refund.
3. The worker is killed at random moments while 60 people pay and half of the webhooks get lost. The result is 60 bookings and 60 captures.

**Audit:** money is taken behind the back of the service, and the audit must refund it, once, and leave good payments alone.

**Waiting room** (`make test-waitroom`)**:** the checks listed in [WAITING_ROOM.md](WAITING_ROOM.md), plus expired, altered, wrong-user and wrong-event tokens.

**Live seat map:** on real Postgres, a viewer gets every seat and then only changes, a slow viewer gets every seat again, 200 viewers cause no more reads than one, and streams outlast the timeouts of the server but end at once when it stops.

**Rate limits:** four limiters on one Redis let exactly the allowed number through, and a Redis that is gone or silent doesn't open the limit or slow requests down.

**Sign-in codes:** Go tests refuse a wrong, old or used code, and the right one after five wrong attempts. 20 guesses at the same moment count as five attempts, 20 people with the right code sign in once, and 20 requests for one address send five emails. **Emails** go to a real mail server in a container. Four workers send each one once, and one that a worker was sending when it was killed still arrives. The browser tests read the codes from the mailbox at localhost:8025. They also reload the page between asking and typing, and lose the answer to asking.

**Tickets:** the code on a ticket is read back from the QR code by another library. Every changed character makes a code invalid, and so does another key. A booking gets its tickets and one email when the money is taken, and none if the capture is refused. The crash tests also count tickets and emails, and one test upgrades a database with old bookings.

**Canceling** (`make test-cancel`)**:** too late by a minute, one of two tickets scanned, not paid yet, someone else's booking, no payment at all, and a second time after the seats were sold again. Then 150 bookings are canceled while ten scans arrive. Either both people get in or the money goes back, never both, and a version that changes only the booking must let someone in. `make test-payments` cancels with 20 clicks and four workers, and breaks the refund before, after and without an answer. `make test-crash` kills the worker before and after a refund. One test undoes the migration with a seat that was sold twice in a row. In the browser, someone cancels, sees the refund arrive, and another browser can choose the seat.

**The gate** (`make test-gate`)**:** 50 scans of one ticket at the same moment let in one person, 20 times in a row, and the other 49 hear that it was used. The same race against a version that looks first and marks later must let in more than one. The same scan sent twice gets the same answer. A ticket for another event stays unused, and a ticket that wasn't paid is not valid. In the browser, Chromium plays a film of a real ticket instead of a camera: the ticket is let in, stays in view without a second scan, goes away, comes back and is refused. Other tests type codes, lose the answer to a scan and block the camera. A real camera is tried by hand.

**Seats side by side:** Go tests draw small halls and check which seats are suggested: the middle of the front, rather a row back than at the wall, never across a taken seat or a gap, and groups that share no seat. In the browser, someone finds seats, asks for others, holds them and compares the order summary.

**HTTP:** responses are validated against `openapi.yaml`, and one test compares its list of endpoints with the router's, so the file can't drift from the code.

**Web, without a browser:** `make test-web` checks the small functions about money, text, time and addresses in a second.

**Browser:** `make test-browser` runs Playwright against the system that `make up` started, once at desktop and once at phone width. Only the admin tests skip the phone. Two browsers compete for a seat, the timer runs out, the page is reloaded, and an answer is lost on the way back. Others pay with a declined card and then a good one, reload the page while paying, or run out of time. Others wait in line until the rate goes up, reload or leave the waiting page, or lose the api while they wait. Someone buys two seats, closes the browser, signs in again and finds both tickets, and the test reads the QR codes from pictures of the screen, in light and dark mode. Someone else who opens the link in the email doesn't see them. Others get a 429 while they hold seats, wait or reload. One test measures how long a second browser takes to show a held seat, and the limit is half a second.

**Admin:** `make test-browser` also creates an event in the admin page, puts 500 people in line and raises the rate. The line must shrink visibly faster within 5 seconds. Another test loses the answer to creating an event and expects one event. Others search the list, add a showtime to a title that exists, stop the line and start it again, and check that the pages fit a phone.

**Titles:** a test in Go upgrades a database from before titles existed and checks that every event keeps its id and gets its title and venue. Another adds the sample data twice and expects no change. In the browser, one title shows three times at two venues, and each time opens its own seats. The labels are tested at their limits, and 50 visitors at once must cause one read of the list. The filters of the home page run against a made-up list, because only then is it known what they have to find.

**Films from TMDB:** Go tests import from a stand-in server. They check that a second import, or four at once, add nothing twice, that a renamed film keeps its id, that films can share a name, that one broken film doesn't stop the others, and that a page of HTML is not stored as a poster. They also check that the token reaches neither an error message nor the picture server, and that old data is deleted in time. The browser tests check the poster, the drawing that replaces a missing one, and the credit. The real TMDB is not part of any test, because that needs someone's token.

**Alerts:** `make test-alerts` runs the alert rules against made-up numbers, including cases that must stay silent: a queue that grows although all is well, a lobby, a paused line and a sold-out event. `make check-alert` does it for real. It holds a seat and finds the trace with its SQL in Jaeger, then stops the worker while people wait, expects `QueueStuck` to fire, and expects it to end once the worker is back.

**Real Stripe:** `make test-stripe` makes the same calls to `fakepay` and to the Stripe sandbox, and expects the same answers. It covers create, decline, 3D Secure, capture, cancel, refund and list. The sandbox half is run by hand with the key from `.env`. It is not in CI, so no key is stored on GitHub. Stripe's own card form is tried by hand after `make up-stripe`.

## Load test

k6 scripts in `loadtest/`. They talk to `fakepay`, not Stripe, because the sandbox allows [25 requests per second and Stripe advises against load testing it](https://docs.stripe.com/rate-limits).

`fakepay` answers after 200 to 800 ms, sends each webhook twice 10% of the time, drops 2% and declines 5% of cards. It signs webhooks with stripe-go's `GenerateTestSignedPayload`, so the real signature check runs.

| Scenario | Setup | Question it answers |
| --- | --- | --- |
| `spike` | All users arrive in 10 seconds. The waiting room admits 100,000 people a minute, which is no limit here. 500 seats. | Do bookings stay correct when nothing protects them? |
| `sale` | The same users with a lobby of 30 seconds and an admission rate of 1,500 per minute | Does the waiting room keep latency flat? |
| `cancel` | Like `spike`, but 4 in 10 buyers cancel after 1 to 5 seconds, with two clicks. The others wait for their seats, even when everything is sold out. | Is a seat sold twice, or a refund lost or paid twice, when seats come back? |
| `limits` | A few users going far too fast, then the same with Postgres paused and with Redis stopped | Do rate limits and 429 work, and can others still buy? |

Each virtual user signs in with only an email, because `SKIP_SIGN_IN_CODE` is on for load tests. It then queues, reads the seat map, picks 1 to 4 seats close to other people's choices, retries on 409 with new seats, then pays (75%), releases the seats (10%) or walks away (15%).

In `spike`, holds last 20 seconds and payments 60, instead of 5 and 10 minutes. Abandoned seats then come back while people still look for them, and a run takes about 2 minutes. `sale` uses the same times. Shoppers in `spike` pass through the waiting room, because a hold needs an admission token, but it lets everyone in at once. It is still the test without protection.

k6 can't read server-sent events. So `api/cmd/loadtest` runs next to it and keeps one live seat map open for each shopper who has the event page open. A shopper chooses from what that page shows, as a person would, and asking for it doesn't load the system under test. People on the waiting page have no stream, as in the browser. This replaces the separate test with 5,000 idle streams that was planned. The first 20 pages stay open until the end.

Each virtual user writes down what it was told when it leaves. `api/cmd/loadtest` then waits until all payments are finished and compares those notes with Postgres and `fakepay`.

**Pass conditions**, checked by that program:

- The five audit queries return zero rows.
- No two virtual users were told that they have the same seat at the same time. Someone who cancels has it from "confirmed" until just before they ask to cancel. This doesn't rely on the database constraint, so it is the real evidence.
- The holds and seats that users were told are confirmed are the same as the bookings in Postgres, and the amounts are the same as the captures in `fakepay`.
- In `cancel`, `fakepay` gave back the whole amount of each canceled booking and nothing for the others. At least one canceled seat was sold again, or the run proves nothing.
- No abandoned hold is still open 1 second past its expiry.
- Every user reported back and something was sold, so a broken script can't pass.
- In no span of time were more people let in than the admission rate allows, and in `sale` people had to wait.
- The pages that stayed open show the same seats as Postgres at the end.
- Server errors are below 0.1%. 409 and 429 are counted separately.
- p95 targets: 150 ms for creating a hold, 50 ms for a queue poll. These are goals, and the README publishes whatever is measured.

**Size.** k6 uses about [1 to 5 MB per virtual user](https://grafana.com/docs/k6/latest/testing-guides/running-large-tests/), so memory decides the number.

| Where | Virtual users | Note |
| --- | --- | --- |
| Laptop | 5,000 if memory allows | Measure 100 first and multiply |
| GitHub Actions (4 CPUs, 16 GB) | 2,000 | k6 and the system share the machine, so latency looks worse than it is |

Every published number states the machine, the user count and the commit.

All k6 users share one IP address. The per-IP limit is raised by configuration for these runs, and the README says so.

`limits` is different, because it is about single answers and not about a crowd. `loadtest/limits.js` runs in four steps, and `run.sh` pauses Postgres and stops Redis between them. It uses the normal limits and checks that:

- someone who buys at a normal pace never sees a 429,
- an account or an address that goes too fast gets 429 with `Retry-After`, and is served again after that time,
- with Postgres paused, bookings above the cap are refused within half a second instead of waiting,
- with Redis stopped, someone with an admission token still buys a seat, and the rate limits still hold.

## Redis locks compared with Postgres holds

The same `spike` scenario, three times:

| Run | Seat ownership | Final check | Expected result |
| --- | --- | --- | --- |
| A | Postgres holds | Postgres constraints | No oversold seats |
| B | Redis `SET NX PX` locks | Postgres constraint on booked seats | No oversold seats, but some people pay and are then refused |
| C | Redis locks | None | Oversold seats when a lock expires during payment or Redis restarts |

`make load-compare` does each of them three times: normally, with slow payments, and with slow payments and a Redis that restarts empty after 20 seconds. In these runs a payment has 30 seconds. "Slow" means that people take 15 to 45 seconds to approve their card, so a third of them are too late.

It reports seats sold, seats sold twice, people whose card was accepted but whose seats were already sold, people who paid after their time was over, and p50 and p95 for holds. All but the last two come from what the shoppers were told. It then measures how many holds and refusals a second each version manages with 40 callers and no HTTP, because a crowd that wants 500 seats never reaches that limit.

It fails if A misses any check of the load test, if B sells a seat twice, or if C doesn't. In the last case the runs would be too easy to prove anything.

These versions compile only with the build tag `lockbench`, and `make lint` checks that the real programs don't contain them. [ADR 0010](adr/0010-redis-lock-comparison.md) says how they work and which choices shape the result.

## Failure demo

`make demo-failure` runs the crowd of `sale` and breaks four things while seats are being sold. The times count from the start of the sale.

| When | What `loadtest/break.sh` does |
| --- | --- |
| 0:15 to 0:35 | Kills one of the two api instances with `docker kill` and starts it again |
| 0:45 to 1:45 | nginx answers 503 to every webhook. `fakepay` never sends a webhook again, so these are lost for good. |
| 2:00 to 2:20 | Kills the worker while people pay and starts it again |
| 2:40 | Kills Redis and starts it again at once. It reads its queue back from the append-only file. |

400 shoppers want 500 seats, and 90 people a minute are let in. With the rate of `sale`, the seats would be gone before the last failure. `make demo-failure SHOPPERS=800` only makes the line longer.

A small program, `loadtest watch`, looks at the sale 4 times a second: it opens the event page through nginx, and reads the line from Redis and the bookings from Postgres. The report shows the line over time, how long each part needed to work again, and the result of each audit query. The [video](seatgate-demo.mp4) shows this demo.

It fails if a check of the load test fails, or if one of these is not true:

- Every failure hit a sale in progress, with people in line, people paying and seats left. While webhooks are blocked, none arrives, and while the worker is dead, nobody is let in. Otherwise the demo would prove nothing.
- Within 35 seconds of each repair, the part works again and bookings follow. Work that a dead worker had begun is free again after 30 seconds.
- No shopper gave up because of an error.

The limit of 0.1% server errors is the one check that is left out. While Redis is gone, asking for the place in line fails and the shopper asks again. The report shows the share.

CI runs it for every pull request.

## Load tests in GitHub Actions

The workflow "Load test" is started by hand: open Actions, choose "Load test" and "Run workflow", and pick `load-sale`, `load-spike`, `load-cancel`, `demo-failure` or `load-compare`. The report appears on the page of the run. The artifact has the report, what each shopper was told, k6's summary and, if the test failed, the logs of all services. The workflow also runs when a pull request changes it.
