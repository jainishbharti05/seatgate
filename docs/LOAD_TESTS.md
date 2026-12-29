# Load test results

`make load-spike` and `make load-sale` run the tests and print these numbers for your machine. `make load-spike SHOPPERS=2000` changes the size of the crowd. [TESTING.md](TESTING.md) says what each shopper does and what is checked.

## With all features: the final numbers

2,000 shoppers for 500 seats, on 2026-12-28, commit 64c36c8, after sign-in codes, tickets, the limit of ten seats and canceling were added. The cloud machine has 4 CPUs and 16 GB, and so has GitHub's. No seat was sold twice in any run, no request failed on our side, and every check passed.

| Cloud machine | `spike` | `spike` again | `sale` |
| --- | --- | --- | --- |
| Seats sold | 500 | 499 | 500 |
| Requests | 10,263 | 10,706 | 63,758 |
| Hold seats, p50 / p95 / p99 | 2.8 / 17 / 31 ms | 3.0 / 22 / 49 ms | 3.0 / 8.3 / 14 ms |
| Load the seat map, p50 / p95 / p99 | 3.3 / 14 / 27 ms | 4.6 / 18 / 33 ms | 2.9 / 9.7 / 19 ms |
| Join the line or ask for the place, p50 / p95 / p99 | 1.2 / 6.7 / 14 ms | 1.3 / 8.6 / 22 ms | 0.9 / 2.7 / 6.9 ms |
| Held seat shown on other pages, p95 | 245 ms | 254 ms | 248 ms |
| Slowest expired hold ended after | 996 ms | 972 ms | 989 ms |

| GitHub | [`spike`](https://github.com/jainishbharti05/seatgate/actions/runs/52375020880) | [`spike` again](https://github.com/jainishbharti05/seatgate/actions/runs/52376392171) | [`sale`](https://github.com/jainishbharti05/seatgate/actions/runs/52376409435) |
| --- | --- | --- | --- |
| Seats sold | 500 | 499 | 500 |
| Requests | 10,714 | 10,727 | 63,001 |
| Hold seats, p50 / p95 / p99 | 8.7 / **160** / 289 ms | 3.8 / 84 / 177 ms | 3.8 / 11 / 22 ms |
| Load the seat map, p50 / p95 / p99 | 75 / 517 / 630 ms | 132 / 720 / 867 ms | 3.3 / 17 / 30 ms |
| Join the line or ask for the place, p50 / p95 / p99 | 5.8 / 169 / 285 ms | 6.2 / 137 / 204 ms | 0.9 / 3.7 / 13 ms |
| Held seat shown on other pages, p95 | 351 ms | 373 ms | 246 ms |
| Slowest expired hold ended after | 990 ms | 992 ms | 930 ms |

**The new features didn't slow the event page down.** To check, the code from day 15 (4896f59) and today's (64c36c8) ran in turns on the cloud machine, twice each, with an empty database every time:

| `spike`, p95 | Day 15 | Today | Day 15 again | Today again |
| --- | --- | --- | --- | --- |
| Hold seats | 18 ms | 18 ms | 15 ms | 17 ms |
| Load the seat map | 15 ms | 16 ms | 12 ms | 15 ms |

**Without the waiting room, GitHub's machines are at their limit.** The seat map took 517 and 720 ms there at the 95th percentile, and one of the two runs missed the goal of 150 ms for holds. On day 15 a machine of the same size at GitHub gave 123 ms for the seat map. The runs in turns show no slower code, so the likely reason is a slower or busier machine, but we can't look into theirs. With the waiting room, the same tests stay fast there too.

The shoppers open the page of the event directly. The home page and the page of a show were not part of any load test. The api keeps their list for 10 seconds, so many visitors at once cause one read.

## Canceling: seats that are sold a second time

`make load-cancel SHOPPERS=2000`, 2026-12-28, one run, commit 64c36c8. The cloud machine (Linux on x86_64, 4 CPUs, 16 GB) ran everything, including k6. 4 in 10 buyers cancel a few seconds after their booking is confirmed, and click twice. Everyone else waits for up to a minute for seats to come back.

| | |
| --- | --- |
| Bookings confirmed, and canceled again | 520, and 207 |
| Canceled seats that someone else bought | **195** |
| Seats with two owners at the same time | **0** |
| Refunds missing, paid twice or with the wrong amount | **0** |
| Server errors | 0 of 13,139 requests |
| Cancel a booking, p50 / p95 / p99 | 4.3 / 22 / 53 ms |
| Hold seats, p50 / p95 / p99 | 2.4 / 18 / 43 ms |

480 of 500 seats had an owner at the end. The rest came back when nobody was looking any more. An earlier run, on commit 350157d, gave the same picture: 194 canceled seats sold again, none with two owners.

## Parts fail during a sale

`make demo-failure` on the cloud machine, one run on 2026-12-28, commit 64c36c8. 400 shoppers want 500 seats, and 90 people a minute are let in. [TESTING.md](TESTING.md#failure-demo) says what is broken and when.

| What failed | For how long | What had to work again | It did after | Bookings confirmed until then |
| --- | --- | --- | --- | --- |
| One of two api instances killed | 20.3 s | The event page | 0.4 s, long before the instance was back | 0 |
| All webhooks refused | 60.1 s | Webhooks | 60.3 s, so 0.2 s after the repair | 54 |
| Worker killed while people paid | 20.1 s | Letting people in | 21.2 s, so 1.1 s after the repair | 0 |
| Redis killed and started again | 0.4 s | Letting people in | 1.1 s, so 0.7 s after the repair | 1 |

- **All 500 seats were sold, and none twice.** All five audit queries found nothing, and the 224 bookings match the money at `fakepay` and what the shoppers were told.
- **Without webhooks, bookings go on.** The worker asks for the state of unfinished payments. Those people waited longer: over the whole run, half of the bookings were confirmed within 2 seconds of the card being accepted, and the slowest took 31 seconds.
- **While the worker is dead, nobody is let in and nothing is confirmed.** Both went on by themselves once it was back.
- **The line survived the kill of Redis.** 0.3% of 23,090 requests failed in the whole run, and nobody had to give up. 15 live seat maps lost their connection and opened it again.

The sale was checked every 250 ms, so the times are only that exact. A run before the last features, on commit f291782, gave the same picture: 500 seats sold, none twice, and at most 1.1 seconds from repair to recovery. In the run in the [video](seatgate-demo.mp4), on 2026-12-29 at commit 0e8a662, one visitor in a browser took part too: 500 seats sold in 230 bookings, none twice, and at most 1.2 seconds from repair to recovery.

## Postgres holds or Redis locks

`make load-compare SHOPPERS=2000` on the cloud machine, one run each on 2026-12-28, commit 64c36c8. 2,000 shoppers want 500 seats, and a payment has 30 seconds. [ADR 0010](adr/0010-redis-lock-comparison.md) says how the Redis versions work.

| Who owns a seat | Run | Seats sold | Sold twice | Paid, seat already sold | Paid too late | Hold p50 / p95 |
| --- | --- | --- | --- | --- | --- | --- |
| **A.** Postgres holds | normal | 500 | **0** | 0 | 0 | 2.6 / 17 ms |
| | slow payments | 365 | **0** | 0 | 23 | 2.4 / 16 ms |
| | slow payments, Redis restart | 376 | **0** | 0 | 27 | 2.6 / 20 ms |
| **B.** Redis locks, checked by Postgres | normal | 500 | **0** | 0 | 0 | 1.5 / 14 ms |
| | slow payments | 500 | **0** | 147 | 0 | 1.4 / 17 ms |
| | slow payments, Redis restart | 492 | **0** | 232 | 0 | 2.0 / 19 ms |
| **C.** Redis locks only | normal | 499 | **0** | 0 | 0 | 1.3 / 11 ms |
| | slow payments | 500 | **188** | 0 | 0 | 1.0 / 14 ms |
| | slow payments, Redis restart | 500 | **414** | 0 | 0 | 2.4 / 15 ms |

No request failed on our side in any run. "Paid" means that the card was accepted. The money of those people was never taken.

**Redis locks are fine until something goes wrong.** In the normal runs all three look the same. When payments are slow, locks end while people are still paying, and someone else gets the same seat. When Redis restarts empty, every lock is gone at once.

**The constraint in Postgres is what prevents a double sale.** B and C differ only in that. But B finds out late: 147 and 232 people had their card accepted and then got no seats, because someone else had bought them. With Postgres holds that happened to nobody.

**What A costs with slow payments.** It sold fewer seats. It ends a hold when its time is over, so slow people lose their seats, and by then many of the others had stopped looking after their minute. 23 and 27 people paid in the moment after their time ran out. B and C let people pay for up to 30 seconds longer, which sells more seats here and is also why so many clash. With a shorter extra time the "slow payments" rows would look better for them. The restart rows show locks lost in the middle of the payment time, which a shorter extra time doesn't prevent.

**Speed.** For a crowd that wants 500 seats, it makes no difference that these runs can show. The p95 of the same hold code in B and C is 14 and 11 ms in the normal runs, and up to 19 ms in the others, so a difference of that size is chance. Measured without HTTP, 40 callers as fast as they can, 10 seconds each:

| | Holds created and released per second | Taken seats refused per second |
| --- | --- | --- |
| A. Postgres holds | 1,562 | 5,852 |
| B. Redis locks, checked by Postgres | 2,233 | 131,169 |
| C. Redis locks only | 2,025 | 134,158 |

- **Redis refuses about 20 times faster,** because a request for a taken seat never reaches Postgres. That is a real advantage. We don't need it yet: the live seat map already keeps most people from asking for taken seats, and the busiest run is far below 5,852 a second.
- **Holding a seat is also faster with Redis here,** by 30 to 40%. B and C run the same code for it and differ by 10%. On day 12, B was slower than A, so one measurement of 10 seconds doesn't say much. The Redis versions write the same rows to Postgres, because payments need them. Without those rows they would be faster.

Two earlier runs gave the same picture. On day 12, before the last features, C sold 191 and 400 seats twice, and A and B none. A trial before that had 227 and 373.

# Earlier runs

Each of these was measured when that part was built. The code has grown since then.

## Day 15: before titles, tickets and canceling

2,000 shoppers for 500 seats, on 2026-12-28. The cloud machine has 4 CPUs and 16 GB. GitHub's has the same, and the run was started by hand from the "Load test" workflow. No seat was sold twice in any of them, and every check passed.

| | `spike` | `spike` again | [`spike` on GitHub](https://github.com/jainishbharti05/seatgate/actions/runs/52297852325) | `sale` |
| --- | --- | --- | --- | --- |
| Commit | 4896f59 | 4896f59 | 19041b4 | 4896f59 |
| Seats sold | 500 | 500 | 500 | 500 |
| Server errors | 0 of 10,179 | 0 of 10,331 | 0 of 10,377 | 0 of 64,124 |
| Hold seats, p50 / p95 / p99 | 4.9 / 71 / 220 ms | 3.8 / 24 / 45 ms | 3.7 / 68 / 177 ms | 4.3 / 11 / 20 ms |
| Load the seat map, p50 / p95 / p99 | 11 / 124 / 167 ms | 6.5 / 28 / 48 ms | 12 / 123 / 175 ms | 4.3 / 16 / 30 ms |
| Join the line or ask for the place, p50 / p95 / p99 | 3.3 / 41 / 99 ms | 1.9 / 11 / 23 ms | 2.7 / 15 / 31 ms | 1.2 / 4.4 / 9.8 ms |
| Held seat shown on other pages, p95 | 300 ms | 250 ms | 301 ms | 239 ms |
| Slowest expired hold ended after | 997 ms | 950 ms | 991 ms | 996 ms |

**`spike` varies by a factor of three between runs of the same code.** Everyone arrives within 10 seconds, k6 needs the same 4 CPUs, and a few busy moments decide the p95. The code from day 9, run on the same machine in between, gave 41 ms. That lies between the two results, so nothing here says that the later days made it slower. All runs stay below the goal of 150 ms.

## Canceling: seats that are sold a second time

`make load-cancel SHOPPERS=2000`, 2026-12-28, one run, commit 350157d. The cloud machine (Linux on x86_64, 4 CPUs, 16 GB) ran everything, including k6. 4 in 10 buyers cancel a few seconds after their booking is confirmed, and click twice. Everyone else waits for up to a minute for seats to come back.

| | |
| --- | --- |
| Bookings confirmed, and canceled again | 514, and 202 |
| Canceled seats that someone else bought | **194** |
| Seats with two owners at the same time | **0** |
| Refunds missing, paid twice or with the wrong amount | **0** |
| Server errors | 0 of 12,830 requests |
| Cancel a booking, p50 / p95 / p99 | 4.5 / 25 / 39 ms |
| Hold seats, p50 / p95 / p99 | 3.2 / 23 / 41 ms |

476 of 500 seats had an owner at the end. The rest came back when nobody was looking any more.

## Day 8: live seat map and waiting room

2026-12-28, one run each, 2,000 shoppers for 500 seats, commit fc958ef. The cloud machine (Linux on x86_64, 4 CPUs, 16 GB) ran everything, including k6. In `spike` everyone is let in at once. In `sale` there is a lobby, and then 1,500 people a minute are let in.

| | `spike`, seat map polled (day 6) | `spike`, live seat map | `sale`, live seat map |
| --- | --- | --- | --- |
| Seats sold twice | **0** | **0** | **0** |
| Seats sold | 499 | 498 | 500 |
| Server errors | 0 of 49,270 requests | 0 of 10,446 requests | 0 of 64,067 requests |
| Hold seats, p50 / p95 / p99 | 123 / 712 / 992 ms | 2.2 / 13 / 26 ms | 2.9 / 6.6 / 11 ms |
| Load the seat map, p50 / p95 / p99 | 1,261 / 2,613 / 2,960 ms | 3.3 / 12 / 20 ms | 2.8 / 7.1 / 13 ms |
| Join the line or ask for the place, p50 / p95 / p99 | not built | 0.9 / 4.4 / 10 ms | 0.7 / 1.6 / 3.8 ms |
| Held seat shown on other pages, p50 / p95 / p99 | not measured | 160 / 246 / 264 ms | 148 / 241 / 253 ms |

Both goals are met: 150 ms for the p95 of a hold and 50 ms for a queue poll.

**The big gain is from the live seat map, not from the waiting room.** Before, every open page asked for all 500 seats every 2 seconds. Now each api instance asks 4 times a second for everyone. The shoppers also changed: they now see quickly which seats are gone, so they try fewer seats that are taken. Part of the drop in requests comes from that.

**What the waiting room adds.** With 2,000 shoppers the system is no longer at its limit, so the waiting room has little left to protect. It halves the p95 of a hold. All 2,000 people had to wait, half of them more than 62 seconds and the longest 106. Nobody was let in faster than the rate allows.

**The limit now is people opening the page.** With 4,000 shoppers in 10 seconds, the p95 of a hold is 207 ms and of loading the seat map 873 ms, still without an error or a seat sold twice. Everyone loads the whole seat map once, before the waiting room, so it doesn't help there. Many of these reads could share one answer. That is not built. The rate limits don't change this, because everyone loads the map only once.

## Day 9: with rate limits

Every request now asks Redis whether its address may go on, and once more for the account. The same cloud machine, 2,000 shoppers, one run each on 2026-12-28, commit b340578:

| | `spike` | `sale` |
| --- | --- | --- |
| Seats sold twice | **0** | **0** |
| Seats sold | 500 | 500 |
| Server errors | 0 of 10,541 requests | 0 of 64,168 requests |
| Hold seats, p50 / p95 / p99 | 3.4 / 24 / 39 ms | 3.4 / 8.3 / 15 ms |
| Load the seat map, p50 / p95 / p99 | 5.2 / 19 / 29 ms | 3.2 / 10 / 17 ms |
| Join the line or ask for the place, p50 / p95 / p99 | 1.6 / 9.1 / 20 ms | 1.0 / 2.8 / 6.7 ms |

That is slower than the day 8 numbers above, by about a millisecond in the middle and up to 11 ms in the p95 of a hold, and still far below the goals. It is one run each, so part of the difference can be chance.

All shoppers share the address of k6, so the limits per address are raised to a million for these runs. The limit per account stays, and in `sale` no shopper reached it. That was not counted in `spike`. `make load-limits` tests the normal limits. It checks answers and publishes no latencies.

## Day 11: what traces and metrics cost

`sale` with 2,000 shoppers on the same cloud machine, one run each on 2026-12-28, commit d99ae0d. With `OBSERVE=1`, Jaeger, Prometheus and Grafana share the machine, and 5% of the requests are traced.

| | Without | With `OBSERVE=1` |
| --- | --- | --- |
| Seats sold twice | **0** | **0** |
| Seats sold | 500 | 500 |
| Server errors | 0 of 63,306 requests | 0 of 63,837 requests |
| Hold seats, p50 / p95 / p99 | 3.1 / 10.0 / 18 ms | 3.8 / 11.2 / 26 ms |
| Load the seat map, p50 / p95 / p99 | 2.7 / 8.3 / 16 ms | 4.1 / 27 / 56 ms |
| Join the line or ask for the place, p50 / p95 / p99 | 1.0 / 3.1 / 6.9 ms | 1.2 / 4.5 / 16 ms |

Holds and the line stay far below their goals. Loading the seat map is slower at the 95th percentile, when everyone arrives at once. One run each can't say how much of that is the measuring itself and how much is three more programs on 4 CPUs.

## Day 6, `spike`: everyone at once, no waiting room

2026-12-27, one run each. All shoppers arrive within 10 seconds and want one of 500 seats. Each machine ran everything, including k6, so latency on separate machines would differ.

- **Laptop:** MacBook Pro with Apple silicon, Docker Desktop with 10 CPUs and 8 GB, commit dd37251
- **Cloud:** Linux on x86_64 with 4 CPUs and 16 GB, commit ff2dbae, which has the same code

| | Laptop, 2,000 shoppers | Cloud, 1,000 shoppers | Cloud, 2,000 shoppers |
| --- | --- | --- | --- |
| Seats sold twice | **0** | **0** | **0** |
| Seats sold | 500 | 500 | 499 |
| Holds refused because someone else was faster | 22,217 | 10,599 | 14,124 |
| Server errors | 0 of 80,276 requests | 0 of 34,692 requests | 0 of 49,270 requests |
| Hold seats, p50 / p95 / p99 | 0.7 / 2.9 / 9.2 ms | 9 / 56 / 173 ms | 123 / 712 / 992 ms |
| Load the seat map, p50 / p95 / p99 | 1.5 / 4.7 / 14 ms | 13 / 228 / 565 ms | 1,261 / 2,613 / 2,960 ms |
| Sign in, p50 / p95 / p99 | 0.5 / 4.0 / 16 ms | 2 / 130 / 582 ms | 353 / 2,015 / 2,252 ms |

The goal of 150 ms for the p95 of a hold is met except with 2,000 shoppers on the cloud machine. Bookings stay correct in every run.

## What is slow, and why

With 2,000 shoppers the cloud machine is out of CPU. The laptop has enough, so its limit is still unknown. Postgres spent 93% of its time on one query, the seat map, because every open page asks for all 500 seats every 2 seconds. Holds and payments together needed less than a tenth.

The live seat map and the waiting room address this. The day 8 results show by how much.

## Day 7, `spike` with the waiting room in the path

Since day 7 a hold needs an admission token, so every shopper joins the queue first. The event admits 100,000 people a minute, so nobody waits. This run shows what the extra step costs, not what a waiting room gains.

Cloud machine, 1,000 shoppers, one run on 2026-12-27, commit 032274c: no seat sold twice, 499 sold, none of 36,083 requests failed. Joining took 1.8 / 54 / 90 ms (p50 / p95 / p99) and holding seats 4 / 51 / 107 ms, about the same as before.

## Pool sizes

The seat map also slows down holds, because both need the same CPU. So the number of connections for reads decides how much is left for holds. With 2,000 shoppers on the cloud machine:

| Read connections per api instance | Hold p95 | Seat map p95 |
| --- | --- | --- |
| 8, the first guess | 724 and 1,217 ms | 1,611 and 2,712 ms |
| **4** | 576 and 712 ms | 1,910 and 2,613 ms |
| 2 | 279 and 312 ms | 2,004 and 2,525 ms |

Two runs each, and they differ a lot. The order for holds was the same every time. It is now 4. With 2, holds were faster still, but sign-in and incoming webhooks use the same connections and would wait behind the seat map. Halving the 20 connections for bookings didn't help, so they stay. 
Measured again on day 8 with the live seat map, and 4,000 shoppers because 2,000 no longer fill the machine. One run each:

| Read connections per api instance | Hold p95 | Seat map p95 | Sign-in p95 |
| --- | --- | --- | --- |
| 8 | 713 ms | 1,679 ms | 1,671 ms |
| **4** | 207 ms | 873 ms | 931 ms |
| 2 | 48 ms | 992 ms | 968 ms |

It stays at 4. 2 is again better for holds, but the live seat map now uses these connections too, together with sign-in and webhooks, and one slow query would then take half of them.

## When an api instance goes away

On the cloud machine, 60 users sent requests without a break for 22 seconds while one instance was stopped and later the other one killed. nginx passed the requests on to the instance that was left, and none of 82,976 failed. An earlier run had 1 failure in 107,690, when Docker removed the dead instance from its DNS at the moment nginx wanted to try the other one. The browser repeats such a request with the same idempotency key.
