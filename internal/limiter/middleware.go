package limiter

import (
	"fmt"
	"log"
	"net/http"
	"strings"
)

// MiddlewareConfig tunes HTTP middleware behaviour.
type MiddlewareConfig struct {
	// TierHeader, if non-empty, is read for dynamic Free/Premium/Admin limits.
	// Only trust this after authenticating the caller in a real deployment.
	TierHeader string
}

// Middleware returns a Decorator-style net/http middleware that enforces
// the distributed token-bucket policy and emits standard rate-limit headers.
func (rl *RateLimiter) Middleware(cfg MiddlewareConfig, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, err := ClientIP(r.RemoteAddr)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		if rl.IsWhitelisted(ip) {
			log.Printf("request from %s bypassed rate limiting (whitelisted)", ip)
			next.ServeHTTP(w, r)
			return
		}

		tier := ""
		if cfg.TierHeader != "" {
			tier = strings.ToLower(strings.TrimSpace(r.Header.Get(cfg.TierHeader)))
		}
		maxTokens, refillRate := rl.ResolveTier(tier)

		// Namespace the Redis key by tier so tiers do not share the same bucket.
		bucketKey := fmt.Sprintf("rl:%s:%s", tierOrDefault(tier), ip)

		allowed, remaining, err := rl.Allow(r.Context(), bucketKey, maxTokens, refillRate)
		if err != nil {
			log.Printf("rate limit check failed for %s: %v", ip, err)
			// Fail closed: prefer denying traffic over unprotected API exposure
			// when Redis is unavailable. Operators may change this policy.
			http.Error(w, "Service Temporarily Unavailable", http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", maxTokens))
		w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", remaining))
		if tier != "" {
			w.Header().Set("X-RateLimit-Tier", tier)
		}

		if !allowed {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func tierOrDefault(tier string) string {
	if tier == "" {
		return "default"
	}
	return tier
}
