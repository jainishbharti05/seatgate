# Waiting room

The waiting room controls how fast people reach the booking endpoints. It protects the system from load and makes the order fair. It does not protect seats from being sold twice. That is Postgres's job, so nothing on this page can cause an oversold seat.

The code is in `api/internal/waitroom`. `make test-waitroom` tests it on real Redis and Postgres.

## What the user goes through

1. They open the event page, choose seats and enter their email. The page calls `POST /api/events/{id}/queue`.
2. If there is spare capacity and nobody is ahead, the response already contains an admission token. They never see a queue.
3. Otherwise they get a position, an estimated wait and a queue ticket, and the browser goes to the waiting page, `/events/{id}/wait`. It polls `GET /api/events/{id}/queue` at the interval the server gives.
4. When admitted, the poll returns an admission token. The browser goes back to the event page, which holds the chosen seats, or asks for others if someone else took them.

The first plan put everyone in line as soon as they opened the event. Now people can look at the seats and choose first, and in a quiet sale nobody notices the waiting room. That is affordable because the live seat map costs the same for 1 and for 2,000 viewers.

The waiting page is a static file that nginx serves, without React. It never asks for the seat map or the event. The chosen seats and the event's name are kept in the browser tab, and so is the ticket, so a reload keeps the place even if Redis loses its data in the meantime. Only the small poll request reaches the API, and that path uses Redis but not Postgres. Each API instance reads the event from Postgres at most once every 5 seconds, and if Postgres doesn't answer it uses what it read before.

## Order: random before the sale opens, first come first served after

The first idea was a short random window at the start of the sale. The window is **before** the sale opens instead, as a lobby.

- Everyone who joins between `lobby_opens_at` and `sale_starts_at` gets a random place among the lobby group.
- Everyone who joins later is placed behind them, in order of arrival.

With a window after opening, nobody can be admitted until it closes, or the first arrivals skip the shuffle. A lobby gives the same fairness with no dead time. The default is 5 minutes.

**What it achieves.** Being 50 milliseconds faster than everyone else is worth nothing if you are in the lobby, so a script gets no benefit from speed.

**Nobody can draw twice.** The random place is an HMAC of the event id and user id with our secret key. It can't be predicted, but it is always the same for one person. The first design drew a new number for each join, and then someone could have left and joined again until they were at the front.

**What it doesn't achieve.** Someone with 100 accounts gets 100 random places. An account needs only an email address that can receive a code, and anyone with a domain has as many as they like. Per-IP limits slow this down but don't stop it. The README must say so.

## Redis keys

All keys for one event share the hash tag `{<event_id>}`, so a script can touch them together, even on a cluster.

| Key | Type | Content |
| --- | --- | --- |
| `wr:{e}:queue` | sorted set | user id, scored by place. Lobby users have a random score below 10^9. Later users have the Redis time in milliseconds, which is always larger. People who arrive in the same millisecond are in order of their id. |
| `wr:{e}:seen` | sorted set | user id, scored by the last time they polled |
| `wr:{e}:admitted` | sorted set | user id, scored by when their admission expires |
| `wr:{e}:bucket` | hash | `tokens` and `ts` for the admission rate, and `total`, how many people were let in so far, for the metrics |
| `wr:{e}:epoch` | string | random id made when the keys are first created. A new value means Redis lost its data. |
| `wr:{e}:restored` | set | users who already used an old ticket in this epoch |
| `wr:{e}:pause` | string with a 30 s expiry | set after data loss, so people can get their places back before admissions resume |

The user id is the member in every set, so one account can't hold two places. A worker sets these keys to expire one day after the event starts.

## Admission rate

Admission is a token bucket inside a Lua script. Redis runs one script at a time and the script uses Redis's own clock, so any number of workers can call it and the total rate stays the same. No leader is needed.

The script is [admit.lua](../api/internal/waitroom/admit.lua).

The worker calls it every 250 ms with a limit of 500. It reads the rates from Postgres each time, so a new rate works at once and nobody is admitted while Postgres is down. The bucket holds at most one second of admissions, so a pause can't build up a large burst.

The admin page changes the rate and shows how many people are in line and how many were let in during the last 10 minutes. People who closed the page count as in line until they reach the front.

People who closed the tab would waste places. If someone reaches the front and has not polled for 120 seconds, they are dropped and use no capacity. The grace is that long because browsers slow down timers in background tabs.

**How many people can be shopping at once.** At most `admit_per_minute × token lifetime`. At 100 per minute and 10 minutes, that is 1,000 people. This is the number to size the booking pool against.

## Joining and polling

[visit.lua](../api/internal/waitroom/visit.lua) does both, in this order:

1. Create the epoch if there is none.
2. If the user is admitted, return that.
3. If they have no place, use their ticket if Redis has lost its data, or give them a place if they are joining. Otherwise answer that they are not queued.
4. Note that they were seen.
5. If they are joining, admit one person if the rate allows it. In a quiet sale that is the person who just joined.
6. Return their place and the length of the queue.

The Go code puts the `admit` function in front of this and runs both as one script with go-redis `Script.Run`. The worker's script is the same function followed by a call to it.

Joining again returns the existing place, so reloading the page doesn't roll again.

**Poll interval.** The server sends `poll_after_ms`: 2 seconds when the wait is under a minute, 5 seconds under 5 minutes, otherwise 15 seconds, each with up to 20% added at random. Before the sale opens, the time until then counts as part of the wait. With 5,000 people waiting at 5 seconds, that is about 1,000 small requests per second.

## Tokens

Both are JWTs signed with HS256 using golang-jwt v5. One service signs and checks them, so a shared 32-byte key from the environment is enough. A public and private key pair would only help if another party had to verify them.

| | Admission token | Queue ticket |
| --- | --- | --- |
| Purpose | Permission to create a hold | Proof of your place, used only if Redis loses data |
| `aud` | `seatgate-booking` | `seatgate-queue` |
| `sub` | user id | user id |
| Other claims | `eid` event id, `iat`, `exp` | `eid`, `epoch`, `score`, `iat`, `exp` |
| Lifetime | 10 minutes from admission | Until one day after the sale opens |
| Header `kid` | Which key signed it. There is one key today. Changing it ends all admissions and tickets, so do that between sales. | Same |

Checks on `POST /holds`, all without a network call:

1. The signature is valid, with `WithValidMethods([]string{"HS256"})` so a token can't choose its own algorithm.
2. `WithAudience`, `WithIssuer` and `WithExpirationRequired` pass.
3. `sub` equals the user in the session cookie, so a token can't be sold or shared separately from the account.
4. `eid` equals the event in the URL.

**Why checkout doesn't check the token.** The first idea was to check it on every booking call. It is checked when creating a hold, but not at checkout. A person admitted 9 minutes ago who just chose seats would otherwise lose them when the token runs out a minute later. At checkout the hold itself is the permission, because it belongs to that user and can only be created with a valid token.

**Limits of stateless tokens.** A token can't be cancelled early. If the admission rate is lowered, people already admitted keep up to 10 minutes. This is accepted.

## When Redis restarts or loses data

| Situation | What happens |
| --- | --- |
| Redis is unreachable | Join and poll return 503 with `Retry-After`. The page says "Reconnecting, your place is saved". People with an admission token keep buying. Nobody new is admitted. |
| It restarts with its append-only file (Docker Compose) | Everything comes back except up to the [last second of writes](https://redis.io/docs/latest/operate/oss_and_stack/management/persistence/). Someone who joined in that second joins again near where they were. |
| It comes back empty (ElastiCache [doesn't support the append-only file](https://docs.aws.amazon.com/AmazonElastiCache/latest/dg/ParameterGroups.Engine.html)) | The epoch is new. Each browser's next poll carries its ticket, the epoch differs, and the user goes back in with their old score. Admissions pause for 30 seconds after the first ticket arrives, so early pollers don't jump ahead. Later tickets don't start the pause again, because stragglers would then stop the sale over and over. |

A ticket works only when its epoch differs from the current one, and once per user per epoch. Without that rule, someone could be admitted, let it expire, and use the old ticket to return to the front every time.

**Known gap.** After a full loss, someone who had been admitted and still has an old ticket can take their old place once more. That gives them one extra turn, never an extra seat. Also, someone brand new who joins in the moment between the loss and the first returning ticket can be admitted right away. The admission rate still applies, so this lets in a few people at most.

## What is tested

`make test-waitroom` checks these on Redis 8, along with expired, altered and stolen tokens:

| Test | Must be true |
| --- | --- |
| First person to join a quiet sale | Admitted at once |
| 200 people join the lobby | Arriving first doesn't help |
| Joining again, or leaving the lobby and joining again | Same place |
| 4 workers admit at 600 per minute for 5 seconds | No more than the rate plus the starting bucket of 10 |
| Someone closed the page 2 minutes ago | Dropped, and the next person gets the place |
| Redis wiped with 400 people waiting, who return in random order | Original order fully restored, nobody admitted during the pause |
| A straggler returns after the pause | Admissions go on |
| Using an old ticket a second time, or someone else's | Refused |
| Redis or Postgres is down | 503 within seconds, or polling goes on without admissions |

During planning, 5,000 people joined the lobby in 74 ms in total over 50 connections, on Redis 7.0.15.
