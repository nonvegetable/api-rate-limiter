-- Reference copy of the Token Bucket Lua script.
-- The runtime binary embeds internal/limiter/token_bucket.lua via go:embed.
-- Keep this file in sync when changing the algorithm for documentation / review.

-- KEYS[1] = bucket key (typically client IP)
-- ARGV[1] = max_tokens (bucket capacity)
-- ARGV[2] = refill_rate (tokens per second)
-- ARGV[3] = now (unix epoch milliseconds)
-- ARGV[4] = key TTL seconds (prevents unbounded Redis growth)
-- Returns: {allowed (0|1), remaining_tokens (floor)}

local key = KEYS[1]
local max_tokens = tonumber(ARGV[1])
local refill_rate = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local ttl_seconds = tonumber(ARGV[4])
local requested = 1.0

local current = redis.call("HMGET", key, "tokens", "last_updated")
local tokens = tonumber(current[1])
local last_updated = tonumber(current[2])

if not tokens or not last_updated then
    tokens = max_tokens
    last_updated = now
else
    local elapsed = now - last_updated
    if elapsed > 0 then
        local tokens_generated = (elapsed / 1000.0) * refill_rate
        tokens = tokens + tokens_generated
        if tokens > max_tokens then
            tokens = max_tokens
        end
        last_updated = now
    end
end

local allowed = 0
if tokens >= requested then
    allowed = 1
    tokens = tokens - requested
end

redis.call("HSET", key, "tokens", tokens, "last_updated", last_updated)
if ttl_seconds and ttl_seconds > 0 then
    redis.call("EXPIRE", key, ttl_seconds)
end

return {allowed, math.floor(tokens)}
