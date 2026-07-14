package config

import (
	"testing"
)

func TestSplitCSV(t *testing.T) {
	t.Parallel()

	got := splitCSV("127.0.0.1, ::1, ")
	if len(got) != 2 || got[0] != "127.0.0.1" || got[1] != "::1" {
		t.Fatalf("unexpected split: %#v", got)
	}
	if splitCSV("") != nil {
		t.Fatal("expected nil for empty input")
	}
}

func TestGetEnvAllowEmpty(t *testing.T) {
	t.Setenv("WHITELIST_IPS", "")
	if got := getEnvAllowEmpty("WHITELIST_IPS", "127.0.0.1,::1"); got != "" {
		t.Fatalf("expected empty string when env is set empty, got %q", got)
	}

	t.Setenv("WHITELIST_IPS", "10.0.0.1")
	if got := getEnvAllowEmpty("WHITELIST_IPS", "127.0.0.1"); got != "10.0.0.1" {
		t.Fatalf("got %q", got)
	}
}

func TestLoadDefaults(t *testing.T) {
	// Clear relevant keys so defaults apply.
	for _, k := range []string{
		"HTTP_ADDR", "REDIS_ADDR", "REDIS_PASSWORD", "REDIS_DB",
		"RATE_LIMIT_MAX_TOKENS", "RATE_LIMIT_REFILL_RATE", "WHITELIST_IPS", "TIER_HEADER",
	} {
		t.Setenv(k, "")
		// Unset properly: empty WHITELIST uses allow-empty semantics only when set.
	}
	// Ensure WHITELIST is truly unset for default path.
	t.Setenv("WHITELIST_IPS", "127.0.0.1,::1")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.RedisAddr != "localhost:6379" {
		t.Fatalf("RedisAddr = %q", cfg.RedisAddr)
	}
	if cfg.DefaultMaxTokens != 5 {
		t.Fatalf("DefaultMaxTokens = %d", cfg.DefaultMaxTokens)
	}
}
