// Package config loads runtime configuration from environment variables
// (and optionally a local .env file via godotenv).
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all tunable settings for the rate limiter service.
type Config struct {
	// Server
	HTTPAddr         string
	ReadTimeout      time.Duration
	WriteTimeout     time.Duration
	IdleTimeout      time.Duration
	ShutdownTimeout  time.Duration

	// Redis
	RedisAddr     string
	RedisPassword string
	RedisDB       int
	RedisKeyTTL   time.Duration

	// Rate limit defaults (used when no tier header is present)
	DefaultMaxTokens  int
	DefaultRefillRate float64

	// Comma-separated IPs that bypass rate limiting (O(1) map lookup)
	WhitelistIPs []string

	// Optional header name clients may send to select a tier (e.g. free|premium|admin).
	// Leave empty to always use default limits. Do not trust this in production
	// without authenticating the caller first.
	TierHeader string
}

// Load reads environment variables, optionally loading a .env file first.
// Missing optional keys fall back to safe production defaults.
func Load() (*Config, error) {
	// Load .env if present; ignore "file not found" so production
	// containers that inject env vars directly still work.
	_ = godotenv.Load()

	cfg := &Config{
		HTTPAddr:          getEnv("HTTP_ADDR", ":8080"),
		ReadTimeout:       getEnvDuration("HTTP_READ_TIMEOUT", 5*time.Second),
		WriteTimeout:      getEnvDuration("HTTP_WRITE_TIMEOUT", 10*time.Second),
		IdleTimeout:       getEnvDuration("HTTP_IDLE_TIMEOUT", 60*time.Second),
		ShutdownTimeout:   getEnvDuration("HTTP_SHUTDOWN_TIMEOUT", 10*time.Second),
		RedisAddr:         getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:     getEnv("REDIS_PASSWORD", ""),
		RedisDB:           getEnvInt("REDIS_DB", 0),
		RedisKeyTTL:       getEnvDuration("REDIS_KEY_TTL", 1*time.Hour),
		DefaultMaxTokens:  getEnvInt("RATE_LIMIT_MAX_TOKENS", 5),
		DefaultRefillRate: getEnvFloat("RATE_LIMIT_REFILL_RATE", 1.0),
		// Empty WHITELIST_IPS= must mean "no whitelist", not the loopback default.
		WhitelistIPs: splitCSV(getEnvAllowEmpty("WHITELIST_IPS", "127.0.0.1,::1")),
		TierHeader:   getEnv("TIER_HEADER", "X-API-Tier"),
	}

	if cfg.DefaultMaxTokens <= 0 {
		return nil, fmt.Errorf("RATE_LIMIT_MAX_TOKENS must be > 0")
	}
	if cfg.DefaultRefillRate <= 0 {
		return nil, fmt.Errorf("RATE_LIMIT_REFILL_RATE must be > 0")
	}
	if cfg.RedisAddr == "" {
		return nil, fmt.Errorf("REDIS_ADDR must not be empty")
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// getEnvAllowEmpty returns the env value even when it is explicitly empty,
// falling back only when the variable is unset.
func getEnvAllowEmpty(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvFloat(key string, fallback float64) float64 {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return f
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
