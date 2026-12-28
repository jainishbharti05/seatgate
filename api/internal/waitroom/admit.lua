-- Moves people from the front of the queue to the admitted ones, as fast as
-- the rate allows. Redis runs one script at a time and `now` is Redis's own
-- clock, so any number of processes can call this and the rate stays the same.
-- Both scripts start with this function. docs/WAITING_ROOM.md explains the keys.
--
-- KEYS: queue seen admitted bucket epoch restored pause
local function admit(now, sale_start, rate, ttl, grace, limit)
  if now < sale_start or rate <= 0 or redis.call('EXISTS', KEYS[7]) == 1 then return 0 end
  redis.call('ZREMRANGEBYSCORE', KEYS[3], '-inf', now)
  local b = redis.call('HMGET', KEYS[4], 'tokens', 'ts')
  local burst = math.max(1, math.ceil(rate / 60)) -- one second of admissions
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
    -- Someone who closed the page is dropped and uses no capacity.
    if now - seen <= grace then
      redis.call('ZADD', KEYS[3], now + ttl, user)
      tokens = tokens - 1
      admitted = admitted + 1
    end
  end
  redis.call('HSET', KEYS[4], 'tokens', tostring(tokens), 'ts', tostring(now))
  if admitted > 0 then redis.call('HINCRBY', KEYS[4], 'total', admitted) end -- for the metrics
  return admitted
end

local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
