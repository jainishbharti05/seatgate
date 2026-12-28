# Decision records

| # | Decision | Compared with the first brief |
| --- | --- | --- |
| [0001](0001-postgres-owns-seats.md) | Postgres is the only authority on seats | Agree, with one correction to the constraints. |
| [0002](0002-expiring-holds.md) | Expired holds are cleared by the next buyer, then by a sweeper | Agree with the goal. The mechanism needed a change. |
| [0003](0003-lock-order-and-nowait.md) | Lock seats in a fixed order and don't wait | New decision, not in the brief. |
| [0004](0004-authorize-then-capture.md) | Authorize the card, book the seat, then capture | Changes the decision to charge and then refund. |
| [0005](0005-idempotency-and-webhook-inbox.md) | Idempotency keys and a webhook inbox in Postgres | Agree, with failures not stored. |
| [0006](0006-waiting-room-in-redis.md) | A waiting room in Redis with a lobby shuffle | Agree with the random window, but moved before the sale opens. |
| [0007](0007-signed-admission-tokens.md) | Admission tokens are checked when creating a hold | Agree with signed tokens. Changes where they are checked. |
| [0008](0008-overload.md) | Refuse early when over capacity | Agree. |
| [0009](0009-seat-updates-from-postgres.md) | Seat map updates are read from Postgres, not relayed by Redis | Disagree. This replaces the Redis relay. |
| [0010](0010-redis-lock-comparison.md) | Compare Redis locks and Postgres holds in three runs | Agree, with a third run added. |
| [0011](0011-stripe-shaped-fake.md) | Load tests use a fake server that speaks Stripe's API | New decision. |
| [0012](0012-libraries.md) | Go libraries | Agree with nearly all. goose is chosen over golang-migrate. |
| [0013](0013-hosting-without-extra-cost.md) | Get the numbers without extra cost | Changes the hosting plan, to avoid extra cost. |
| [0014](0014-email-only-sign-in.md) | Sign in with an email and nothing else. Replaced by 0016. | Fills a gap. The brief needs accounts but doesn't list them. |
| [0015](0015-movies-from-tmdb.md) | Copy films from TMDB into Postgres | Not in the brief. Added with the second set of features. |
| [0016](0016-sign-in-with-an-email-code.md) | Sign in with a code sent by email | Not in the brief. Added with the second set of features. |
| [0017](0017-signed-ticket-codes.md) | A signed code on each ticket | Not in the brief. Added with the second set of features. |
| [0018](0018-one-scan-per-ticket.md) | One scan per ticket, decided by Postgres | Not in the brief. Added with the second set of features. |
| [0019](0019-a-limit-per-person.md) | Ten seats per person, counted after the hold is inserted | Not in the brief. Added with the second set of features. |
| [0020](0020-cancel-frees-the-seats-first.md) | Canceling frees the seats at once, the refund follows | Not in the brief. Added with the second set of features. |
