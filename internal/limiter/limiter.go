// Package limiter implements a distributed Token Bucket rate limiter
// backed by Redis and an atomic Lua script.
package limiter

import (
	"context"
	_ "embed"
	"fmt"
	"net"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed token_bucket.lua
var tokenBucketLua string

// TierConfig defines capacity and refill speed for a named API tier.
type TierConfig struct {
	MaxTokens  int
	RefillRate float64
}

// DefaultTiers is the built-in Free / Premium / Admin tier map.
var DefaultTiers = map[string]TierConfig{
	"free":    {MaxTokens: 5, RefillRate: 1.0},
	"premium": {MaxTokens: 20, RefillRate: 5.0},
	"admin":   {MaxTokens: 100, RefillRate: 20.0},
}

// Options configures a RateLimiter instance.
type Options struct {
	MaxTokens  int
	RefillRate float64
	RedisAddr  string
	Password   string
	DB         int
	// KeyTTL expires idle buckets so Redis memory stays bounded.
	KeyTTL time.Duration
	// Whitelist is an O(1) set of IPs that skip rate limiting.
	Whitelist []string
	// Tiers maps tier name -> limits. Nil uses DefaultTiers.
	Tiers map[string]TierConfig
}

// RateLimiter is a production Token Bucket limiter with Redis state.
type RateLimiter struct {
	maxTokens  int
	refillRate float64
	keyTTL     time.Duration
	redis      *redis.Client
	script     *redis.Script
	whitelist  map[string]bool
	tiers      map[string]TierConfig
}

// New creates a RateLimiter, pings Redis, and builds the whitelist map.
func New(ctx context.Context, opts Options) (*RateLimiter, error) {
	if opts.MaxTokens <= 0 {
		return nil, fmt.Errorf("max tokens must be > 0")
	}
	if opts.RefillRate <= 0 {
		return nil, fmt.Errorf("refill rate must be > 0")
	}
	if opts.RedisAddr == "" {
		return nil, fmt.Errorf("redis address is required")
	}
	if opts.KeyTTL <= 0 {
		opts.KeyTTL = time.Hour
	}

	tiers := opts.Tiers
	if tiers == nil {
		tiers = DefaultTiers
	}

	wl := make(map[string]bool, len(opts.Whitelist))
	for _, ip := range opts.Whitelist {
		if ip != "" {
			wl[ip] = true
		}
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:         opts.RedisAddr,
		Password:     opts.Password,
		DB:           opts.DB,
		DialTimeout:  5 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
		PoolSize:     20,
		MinIdleConns: 2,
	})

	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("failed to connect to Redis at %s: %w", opts.RedisAddr, err)
	}

	return &RateLimiter{
		maxTokens:  opts.MaxTokens,
		refillRate: opts.RefillRate,
		keyTTL:     opts.KeyTTL,
		redis:      rdb,
		script:     redis.NewScript(tokenBucketLua),
		whitelist:  wl,
		tiers:      tiers,
	}, nil
}

// Close releases the Redis connection pool.
func (rl *RateLimiter) Close() error {
	if rl.redis == nil {
		return nil
	}
	return rl.redis.Close()
}

// IsWhitelisted reports whether ip is in the O(1) whitelist map.
func (rl *RateLimiter) IsWhitelisted(ip string) bool {
	return rl.whitelist[ip]
}

// ResolveTier returns limits for a named tier, or defaults if unknown/empty.
func (rl *RateLimiter) ResolveTier(tier string) (maxTokens int, refillRate float64) {
	if tier != "" {
		if t, ok := rl.tiers[tier]; ok {
			return t.MaxTokens, t.RefillRate
		}
	}
	return rl.maxTokens, rl.refillRate
}

// Allow runs the atomic Lua token-bucket script for key.
// remaining is the floor of tokens left after this decision.
func (rl *RateLimiter) Allow(ctx context.Context, key string, maxTokens int, refillRate float64) (allowed bool, remaining int, err error) {
	if maxTokens <= 0 {
		maxTokens = rl.maxTokens
	}
	if refillRate <= 0 {
		refillRate = rl.refillRate
	}

	ttlSeconds := int(rl.keyTTL.Seconds())
	if ttlSeconds < 1 {
		ttlSeconds = 3600
	}

	result, err := rl.script.Run(
		ctx,
		rl.redis,
		[]string{key},
		maxTokens,
		refillRate,
		time.Now().UnixMilli(),
		ttlSeconds,
	).Result()
	if err != nil {
		return false, 0, fmt.Errorf("redis script execution failed: %w", err)
	}

	vals, ok := result.([]interface{})
	if !ok || len(vals) < 2 {
		return false, 0, fmt.Errorf("unexpected redis script result type %T", result)
	}

	allowedInt, err := toInt64(vals[0])
	if err != nil {
		return false, 0, fmt.Errorf("parse allowed: %w", err)
	}
	remainingInt, err := toInt64(vals[1])
	if err != nil {
		return false, 0, fmt.Errorf("parse remaining: %w", err)
	}

	return allowedInt == 1, int(remainingInt), nil
}

// ClientIP extracts the remote IP from r.RemoteAddr only.
// We intentionally do NOT trust X-Forwarded-For / X-Real-IP by default:
// those headers are spoofable unless set by a trusted reverse proxy.
func ClientIP(remoteAddr string) (string, error) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		// Some environments pass a bare IP without a port.
		if ip := net.ParseIP(remoteAddr); ip != nil {
			return ip.String(), nil
		}
		return "", fmt.Errorf("invalid remote address %q: %w", remoteAddr, err)
	}
	return host, nil
}

func toInt64(v interface{}) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case int:
		return int64(n), nil
	case string:
		var parsed int64
		_, err := fmt.Sscan(n, &parsed)
		return parsed, err
	default:
		return 0, fmt.Errorf("unsupported numeric type %T", v)
	}
}
