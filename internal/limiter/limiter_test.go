package limiter

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{name: "ipv4 with port", in: "203.0.113.10:54321", want: "203.0.113.10"},
		{name: "ipv6 with port", in: "[2001:db8::1]:443", want: "2001:db8::1"},
		{name: "bare ipv4", in: "192.0.2.1", want: "192.0.2.1"},
		{name: "invalid", in: "not-an-address", wantErr: true},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ClientIP(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got ip=%q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestResolveTier(t *testing.T) {
	t.Parallel()

	rl := &RateLimiter{
		maxTokens:  5,
		refillRate: 1.0,
		tiers:      DefaultTiers,
	}

	max, rate := rl.ResolveTier("premium")
	if max != 20 || rate != 5.0 {
		t.Fatalf("premium: got max=%d rate=%v", max, rate)
	}

	max, rate = rl.ResolveTier("unknown")
	if max != 5 || rate != 1.0 {
		t.Fatalf("default fallback: got max=%d rate=%v", max, rate)
	}
}

func TestIsWhitelisted(t *testing.T) {
	t.Parallel()

	rl := &RateLimiter{
		whitelist: map[string]bool{"127.0.0.1": true, "::1": true},
	}
	if !rl.IsWhitelisted("127.0.0.1") {
		t.Fatal("expected loopback whitelisted")
	}
	if rl.IsWhitelisted("203.0.113.1") {
		t.Fatal("expected public IP not whitelisted")
	}
}

func TestMiddlewareWhitelistBypass(t *testing.T) {
	t.Parallel()

	rl := &RateLimiter{
		maxTokens:  1,
		refillRate: 1,
		whitelist:  map[string]bool{"127.0.0.1": true},
		tiers:      DefaultTiers,
	}

	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rr := httptest.NewRecorder()

	rl.Middleware(MiddlewareConfig{}, next).ServeHTTP(rr, req)

	if !called {
		t.Fatal("expected next handler to be called for whitelisted IP")
	}
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
}

func TestToInt64(t *testing.T) {
	t.Parallel()

	n, err := toInt64(int64(7))
	if err != nil || n != 7 {
		t.Fatalf("int64: n=%d err=%v", n, err)
	}
	n, err = toInt64(3)
	if err != nil || n != 3 {
		t.Fatalf("int: n=%d err=%v", n, err)
	}
	_, err = toInt64(struct{}{})
	if err == nil {
		t.Fatal("expected error for unsupported type")
	}
}
