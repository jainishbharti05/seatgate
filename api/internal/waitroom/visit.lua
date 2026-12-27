-- One person joins or asks for their position. Follows admit.lua.
--
-- ARGV: user mode lobby_score sale_start rate ttl grace ticket_epoch ticket_score new_epoch
local user, mode = ARGV[1], ARGV[2]
redis.call('SET', KEYS[5], ARGV[10], 'NX')
local epoch = redis.call('GET', KEYS[5])

local until_ms = tonumber(redis.call('ZSCORE', KEYS[3], user) or '0')
if until_ms > now then return {'admitted', tostring(until_ms), '0', '0', epoch} end

local score = redis.call('ZSCORE', KEYS[1], user)
if not score then
  -- A ticket from another epoch means that Redis lost its data since then. It
  -- works once, or an old ticket would always lead back to the front.
  if ARGV[8] ~= '' and ARGV[8] ~= epoch and redis.call('SADD', KEYS[6], user) == 1 then
    score = ARGV[9]
    -- Only the first one starts the pause. If everyone did, people who come
    -- back late would stop the sale again and again.
    if redis.call('SCARD', KEYS[6]) == 1 then redis.call('SET', KEYS[7], '1', 'PX', 30000) end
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
