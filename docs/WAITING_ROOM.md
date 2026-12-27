# Waiting room

The waiting room controls how fast people reach the booking endpoints. It protects the system from load and makes the order fair. It does not protect seats from being sold twice. That is Postgres's job, so nothing on this page can cause an oversold seat.

The two Lua scripts below were run against Redis 7.0.15 while planning. Results are at the end.

## What the user goes through

1. They open the event page. If `lobby_opens_at` has passed, the page calls `POST /api/events/{id}/queue`.
2. If there is spare capacity and nobody is ahead, the response already contains an admission token. They never see a queue.
3. Otherwise they get a position, an estimated wait and a queue ticket. The page polls `GET /api/events/{id}/queue` at the interval the server gives.
4. When admitted, the poll returns an admission token. The page sends it when creating a hold.

The waiting page is a static file. Only the small poll request reaches the API, and that path uses Redis but not Postgres.

## Order: random before the sale opens, first come first served after

The first idea was a short random window at the start of the sale. The window is **before** the sale opens instead, as a lobby.

- Everyone who joins between `lobby_opens_at` and `sale_starts_at` gets a random place among the lobby group.
- Everyone who joins later is placed behind them, in order of arrival.

With a window after opening, nobody can be admitted until it closes, or the first arrivals skip the shuffle. A lobby gives the same fairness with no dead time. The default is 5 minutes.

**What it achieves.** Being 50 milliseconds faster than everyone else is worth nothing if you are in the lobby, so a script gets no benefit from speed.

**What it doesn't achieve.** Someone with 100 accounts gets 100 random places. With email-only sign-in, accounts are free. Per-IP limits slow this down but don't stop it. The README must say so.

## Redis keys

All keys for one event share the hash tag `{<event_id>}`, so a script can touch them together, even on a cluster.

| Key | Type | Content |
| --- | --- | --- |
| `wr:{e}:queue` | sorted set | user id, scored by place. Lobby users have a random score below 10^9. Later users have the Redis time in milliseconds, which is always larger. |
| `wr:{e}:seen` | sorted set | user id, scored by the last time they polled |
| `wr:{e}:admitted` | sorted set | user id, scored by when their admission expires |
| `wr:{e}:bucket` | hash | `tokens` and `ts` for the admission rate |
| `wr:{e}:epoch` | string | random id made when the keys are first created. A new value means Redis lost its data. |
| `wr:{e}:restored` | set | users who already used an old ticket in this epoch |
| `wr:{e}:pause` | string with a 30 s expiry | set after data loss, so people can get their places back before admissions resume |

The user id is the member in every set, so one account can't hold two places. A worker sets these keys to expire one day after the event starts.

## Admission rate

Admission is a token bucket inside a Lua script. Redis runs one script at a time and the script uses Redis's own clock, so any number of workers can call it and the total rate stays the same. No leader is needed.

```lua
-- admit
-- KEYS: queue seen admitted bucket epoch restored pause
local function admit(now, sale_start, rate, ttl, grace, limit)
  if now < sale_start or rate <= 0 or redis.call('EXISTS', KEYS[7]) == 1 then return 0 end
  redis.call('ZREMRANGEBYSCORE', KEYS[3], '-inf', now)
  local b = redis.call('HMGET', KEYS[4], 'tokens', 'ts')
  local burst = math.max(1, math.ceil(rate / 60))
  local tokens = tonumber(b[1]) or burst
  local ts = tonumber(b[2]) or now
  tokens = math.min(burst, tokens + math.max(0, now - ts) * rate / 60000)
  local admitted = 0
  for _ = 1, limit do
    if tokens < 1 then break end
    local head = redis.call('ZPOPMIN', KEYS[1])
    if #head == 0 then break end
    local user = head[1]
    local seen = tonumber(redis.call('ZSCORE', KEYS[2], user) or '0')
    redis.call('ZREM', KEYS[2], user)
    if now - seen <= grace then
      redis.call('ZADD', KEYS[3], now + ttl, user)
      tokens = tokens - 1
      admitted = admitted + 1
    end
  end
  redis.call('HSET', KEYS[4], 'tokens', tostring(tokens), 'ts', tostring(now))
  return admitted
end
```

The worker calls it every 250 ms with a limit of 500. The bucket holds at most one second of admissions, so a pause can't build up a large burst.

People who closed the tab would waste places. If someone reaches the front and has not polled for 120 seconds, they are dropped and use no capacity. The grace is that long because browsers slow down timers in background tabs.

**How many people can be shopping at once.** At most `admit_per_minute × token lifetime`. At 100 per minute and 10 minutes, that is 1,000 people. This is the number to size the booking pool against.

## Joining and polling

```lua
-- visit
-- ARGV: user mode random_score sale_start rate ttl grace ticket_epoch ticket_score new_epoch
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
local user, mode = ARGV[1], ARGV[2]
redis.call('SET', KEYS[5], ARGV[10], 'NX')
local epoch = redis.call('GET', KEYS[5])

local until_ms = tonumber(redis.call('ZSCORE', KEYS[3], user) or '0')
if until_ms > now then return {'admitted', tostring(until_ms), '0', '0', epoch} end

local score = redis.call('ZSCORE', KEYS[1], user)
if not score then
  if ARGV[8] ~= '' and ARGV[8] ~= epoch and redis.call('SADD', KEYS[6], user) == 1 then
    score = ARGV[9]
    redis.call('SET', KEYS[7], '1', 'NX', 'PX', 30000)
  elseif mode == 'join' then
    score = now < tonumber(ARGV[4]) and ARGV[3] or tostring(now)
  else
    return {'not_queued', '0', '0', '0', epoch}
  end
  redis.call('ZADD', KEYS[1], score, user)
end
redis.call('ZADD', KEYS[2], now, user)

if mode == 'join' then
  admit(now, tonumber(ARGV[4]), tonumber(ARGV[5]), tonumber(ARGV[6]), tonumber(ARGV[7]), 1)
  until_ms = tonumber(redis.call('ZSCORE', KEYS[3], user) or '0')
  if until_ms > now then return {'admitted', tostring(until_ms), '0', '0', epoch} end
end
return {'waiting', tostring(score), tostring(redis.call('ZRANK', KEYS[1], user) + 1),
        tostring(redis.call('ZCARD', KEYS[1])), epoch}
```

The Go code joins the `admit` function and this body into one script and runs it with go-redis `Script.Run`. The worker's script is the same function followed by a call to it.

`random_score` is a number below 10^9 from Go's `crypto/rand`. It is used only the first time a user joins. Joining again returns the existing place, so reloading the page doesn't roll again.

**Poll interval.** The server sends `poll_after_ms`: 2 seconds when the wait is under a minute, 5 seconds under 5 minutes, otherwise 15 seconds, each with up to 20% random variation. With 5,000 people waiting at 5 seconds, that is about 1,000 small requests per second.

## Tokens

Both are JWTs signed with HS256 using golang-jwt v5. One service signs and checks them, so a shared 32-byte key from the environment is enough. A public and private key pair would only help if another party had to verify them.

| | Admission token | Queue ticket |
| --- | --- | --- |
| Purpose | Permission to create a hold | Proof of your place, used only if Redis loses data |
| `aud` | `seatgate-booking` | `seatgate-queue` |
| `sub` | user id | user id |
| Other claims | `eid` event id, `iat`, `exp` | `eid`, `epoch`, `score`, `iat`, `exp` |
| Lifetime | 10 minutes from admission | Until one day after the sale opens |
| Header `kid` | Which key signed it, so keys can be rotated | Same |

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
| It comes back empty (ElastiCache [doesn't support the append-only file](https://docs.aws.amazon.com/AmazonElastiCache/latest/dg/ParameterGroups.Engine.html)) | The epoch is new. Each browser's next poll carries its ticket, the epoch differs, and the user goes back in with their old score. Admissions pause for 30 seconds after the first ticket arrives, so early pollers don't jump ahead. |

A ticket works only when its epoch differs from the current one, and once per user per epoch. Without that rule, someone could be admitted, let it expire, and use the old ticket to return to the front every time.

**Known gap.** After a full loss, someone who had been admitted and still has an old ticket can take their old place once more. That gives them one extra turn, never an extra seat. Also, someone brand new who joins in the moment between the loss and the first returning ticket can be admitted right away. The admission rate still applies, so this lets in a few people at most.

## What was tested during planning

| Test | Result |
| --- | --- |
| First person to join a quiet sale | Admitted at once |
| 5,000 people join the lobby | 74 ms in total over 50 connections |
| Does arriving first help? | Of the first 500 arrivals, 46 were in the first 500 places. Pure chance gives about 50. |
| Joining again | Same place |
| 4 workers admitting at 600 per minute for 10 seconds | 108 admitted. The limit is 100 plus a starting bucket of 10. |
| Redis wiped with 4,892 people waiting, who return in random order | Original order fully restored, nobody admitted during the pause |
| Using an old ticket a second time | Refused |

