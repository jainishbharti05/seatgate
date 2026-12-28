# 0019. Ten seats per person, counted after the hold is inserted

Status: accepted, 2026-12-28.

**Compared with the first brief:** not in it. Added with the second set of features.

## Context

Someone could hold 6 seats, pay, and start again until the show was sold out. A limit has to count what they have bought before. Counting is easy, but two requests can both count before either one adds its seats, and then both are allowed.

## Decision

- **Six seats at a time and ten per event**, both stored with the event. A constraint keeps the total at least as high as the seats per hold.
- **Count after inserting the hold, in the same transaction.** A unique index allows one open hold per person and event. So once the insert has succeeded, nobody else can be adding seats for this person: other requests are refused, and a payment that is just turning the hold before into a booking has either finished or makes the insert wait. The count is its own statement, so it [sees everything that was committed before it](https://www.postgresql.org/docs/current/transaction-iso.html#XACT-READ-COMMITTED).
- **Only bought seats count**, from the moment the card is accepted. Seats that were held and released don't.
- **The answer says how many the person has** (`seat_limit`, with `limit` and `booked`), so the page can say how many are left.

## Alternatives

- **Count first, then insert.** A payment that finishes between the two is missed. `make test-holds` runs this version too, and it gets past the limit.
- **A counter per person and event.** One more row that every hold, payment and cancellation has to keep right. The bookings already say it.
- **Lock the row of the user.** Works, but the unique index already gives the same order without another lock.

## Consequences

- One more small query per hold, on an index that exists already.
- The limit is per account. Someone with five email addresses can have fifty seats.
- A booking that is cancelled later must not count. The query only counts the states `pending_capture` and `confirmed`, so any new state is left out.

## Seats side by side

`GET /api/events/{id}/seats/together` finds free neighbours in one row. A row further back counts as much as a seat further to the side. It returns the five best groups that share no seat, in random order. If it returned only the best one, a crowd would get the same answer, and all but one would be refused. It reads the seat map and locks nothing. A suggestion can be taken by someone else before it is held, and then the normal refusal applies.
