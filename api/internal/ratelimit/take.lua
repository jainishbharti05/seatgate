-- Decides whether one more request is within a limit. Instead of counting, it
-- keeps one time per person: when everything they have asked for so far would be
-- done at the steady rate. Each request moves that time one interval ahead, and
-- a request is refused if it is then more than a full burst ahead of now. This
-- is known as the generic cell rate algorithm, and allows the same as a bucket
-- of tokens. Redis runs one script at a time and `now` is its own clock, so all
-- api instances together keep to one limit.
--
-- KEYS: the person   ARGV: interval in microseconds, burst
-- Returns the microseconds to wait, or 0 if the request may go on.
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000000 + tonumber(t[2])
local interval = tonumber(ARGV[1])
local done = math.max(now, tonumber(redis.call('GET', KEYS[1]) or '0')) + interval
local wait = done - now - interval * tonumber(ARGV[2])
if wait > 0 then return wait end
-- After that time the person is the same as someone new, so the key can go.
redis.call('SET', KEYS[1], string.format('%.0f', done), 'PX', math.ceil((done - now) / 1000))
return 0
