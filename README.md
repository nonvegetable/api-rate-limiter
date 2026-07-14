# Distributed API Rate Limiter

[![CI](https://github.com/nonvegetable/api-rate-limiter/actions/workflows/ci.yml/badge.svg)](https://github.com/nonvegetable/api-rate-limiter/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go)](https://go.dev/)
[![License](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

A production-oriented, **distributed HTTP rate limiter** written in Go.  
It enforces a **Token Bucket** policy across many application instances by keeping bucket state in **Redis**, updated through an **atomic Lua script** so concurrent requests never race on shared counters.

Designed as drop-in `net/http` **middleware** (Decorator pattern), with **O(1) IP whitelist** lookups and a **dynamic tiering** model (Free / Premium / Admin).

---

## Architecture overview

```
                    ┌──────────────────────────────────────┐
  Client ──HTTP──►  │  Go API (cmd/server)                  │
                    │                                      │
                    │  1. Extract client IP (RemoteAddr)    │
                    │  2. O(1) whitelist map lookup        │
                    │  3. Resolve Free/Premium/Admin tier  │
                    │  4. Decorator middleware → Allow()   │
                    └──────────────────┬───────────────────┘
                                       │ EVAL (Lua)
                                       ▼
                    ┌──────────────────────────────────────┐
                    │  Redis                               │
                    │  Hash: tokens + last_updated         │
                    │  Atomic refill + consume in one Lua  │
                    │  EXPIRE on keys → bounded memory     │
                    └──────────────────────────────────────┘
```

### Why Redis + Lua?

| Concern | Approach |
|--------|----------|
| Multi-instance consistency | Shared Redis state, not in-process maps |
| Distributed races | Single `EVAL` script: read → refill → decide → write is atomic |
| Memory growth | Per-key `EXPIRE` (configurable TTL) |
| Hot path cost | Hash ops + O(1) whitelist; no per-request locks in Go |

### Token Bucket (brief)

Each client (IP + tier) owns a bucket:

- **Capacity** (`max_tokens`) — burst allowance  
- **Refill rate** (tokens/sec) — sustained throughput  
- On every request the Lua script refills based on elapsed milliseconds, then tries to consume one token.

### Dynamic tiers

| Tier | Max tokens | Refill / sec |
|------|------------|--------------|
| `free` | 5 | 1.0 |
| `premium` | 20 | 5.0 |
| `admin` | 100 | 20.0 |

Send header `X-API-Tier: premium` (configurable via `TIER_HEADER`).  
**Security note:** only trust tier headers after authenticating the caller (API key / JWT). Spoofing is trivial otherwise.

---

## Project layout

```
.
├── cmd/server/           # main.go — HTTP process entrypoint
├── internal/
│   ├── config/           # env / .env loading (godotenv)
│   └── limiter/          # Token bucket, Redis, middleware, embedded Lua
│       └── token_bucket.lua
├── scripts/              # Reference copy of the Lua script
├── .github/workflows/    # CI: lint, gosec, go test -race, build
├── Dockerfile            # Multi-stage → distroless nonroot image
├── docker-compose.yml    # API + Redis on a shared bridge network
├── .env.example
└── README.md
```

| Former flat file | New location |
|------------------|--------------|
| `main.go` | `cmd/server/main.go` |
| `limiter.go` | `internal/limiter/limiter.go` + `middleware.go` |
| Lua (was inline string) | `internal/limiter/token_bucket.lua` (embedded) + `scripts/token_bucket.lua` |

---

## Prerequisites

- **Go** 1.26+ (for local `go run` / tests)
- **Docker** & **Docker Compose** v2 (recommended Quickstart)
- **Redis** 7+ (pulled automatically via Compose)

---

## Quickstart (Docker Compose)

```bash
# 1. Clone
git clone https://github.com/nonvegetable/api-rate-limiter.git
cd api-rate-limiter

# 2. Optional: local env overrides
cp .env.example .env

# 3. Build and start API + Redis
docker compose up --build -d

# 4. Health check
curl -i http://127.0.0.1:8080/healthz

# 5. Rate-limited ping
curl -i http://127.0.0.1:8080/ping
```

Stop and remove containers:

```bash
docker compose down
```

### Local development (without Docker for the Go process)

```bash
# Start Redis only
docker compose up -d redis
# Publish Redis to the host for this workflow:
# temporarily set ports: ["127.0.0.1:6379:6379"] on the redis service,
# or run: docker run -d --name redis -p 127.0.0.1:6379:6379 redis:7-alpine

cp .env.example .env
# REDIS_ADDR=localhost:6379

go run ./cmd/server
```

---

## curl examples — rate limit headers

Default limits (5 tokens, 1 token/sec refill):

```bash
# Successful request — note the custom headers
curl -i http://127.0.0.1:8080/ping
```

Example response:

```http
HTTP/1.1 200 OK
X-RateLimit-Limit: 5
X-RateLimit-Remaining: 4
Content-Type: text/plain; charset=utf-8

pong
```

Burn the bucket quickly:

```bash
for i in $(seq 1 8); do
  echo "=== request $i ==="
  curl -s -D - -o /dev/null http://127.0.0.1:8080/ping | grep -E 'HTTP/|X-RateLimit|Retry-After'
done
```

When exhausted:

```http
HTTP/1.1 429 Too Many Requests
X-RateLimit-Limit: 5
X-RateLimit-Remaining: 0
Retry-After: 1

Rate limit exceeded
```

Premium tier (higher ceiling):

```bash
curl -i -H "X-API-Tier: premium" http://127.0.0.1:8080/ping
```

```http
HTTP/1.1 200 OK
X-RateLimit-Limit: 20
X-RateLimit-Remaining: 19
X-RateLimit-Tier: premium
```

---

## Configuration

All settings load from environment variables. Optionally place them in `.env` (loaded via [godotenv](https://github.com/joho/godotenv)); the file is ignored by git.

See **[`.env.example`](.env.example)** for the full list. Key variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `HTTP_ADDR` | `:8080` | Listen address |
| `REDIS_ADDR` | `localhost:6379` | Redis host:port |
| `REDIS_PASSWORD` | _(empty)_ | Redis AUTH password |
| `REDIS_KEY_TTL` | `1h` | Idle bucket expiry |
| `RATE_LIMIT_MAX_TOKENS` | `5` | Default capacity |
| `RATE_LIMIT_REFILL_RATE` | `1.0` | Default tokens/sec |
| `WHITELIST_IPS` | `127.0.0.1,::1` | Bypass list (CSV) |
| `TIER_HEADER` | `X-API-Tier` | Dynamic tier header name |

---

## Security notes

This release hardens several common pitfalls:

- **No trusted `X-Forwarded-For` by default** — client IP comes from `RemoteAddr` only, avoiding trivial limit bypass via spoofed headers. Enable proxy-aware IP extraction only behind a trusted reverse proxy that overwrites those headers.
- **HTTP timeouts** — `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout` mitigate Slowloris-style connection holds.
- **Fail closed on Redis errors** — middleware returns `503` rather than silently allowing unlimited traffic.
- **Redis key TTL** — prevents unbounded growth of per-IP hashes.
- **Non-root distroless image** — small attack surface, no shell in production containers.
- **Redis not published to the host** in Compose by default — only the API is bound to `127.0.0.1:8080`.

### Run gosec locally

```bash
# Install
go install github.com/securego/gosec/v2/cmd/gosec@latest

# Scan the module (exclude vendor if present)
gosec -exclude-dir=vendor ./...

# JSON report for CI artifacts
gosec -fmt=json -out=gosec-report.json ./...
```

Also recommended:

```bash
go test -race ./...
go vet ./...
golangci-lint run ./...
```

---

## Using the middleware in your app

```go
rl, err := limiter.New(ctx, limiter.Options{
    MaxTokens:  5,
    RefillRate: 1.0,
    RedisAddr:  "localhost:6379",
    KeyTTL:     time.Hour,
    Whitelist:  []string{"127.0.0.1", "::1"},
})
// handle err, defer rl.Close()

mux := http.NewServeMux()
mux.HandleFunc("/api/resource", yourHandler)

http.ListenAndServe(":8080", rl.Middleware(limiter.MiddlewareConfig{
    TierHeader: "X-API-Tier",
}, mux))
```

---

## CI/CD

Every push and pull request to `main` runs [`.github/workflows/ci.yml`](.github/workflows/ci.yml):

1. `golangci-lint`
2. `gosec`
3. `go test -race ./...` (with a Redis service container)
4. `go vet` + production binary build

---

## License

This project is licensed under the [MIT License](LICENSE).

---

## Roadmap ideas

- [ ] Authenticated API keys mapped to tiers (replace trust-on-header)
- [ ] Prometheus metrics (`rate_limit_allowed_total`, `rate_limit_denied_total`)
- [ ] Optional trusted-proxy CIDR list for `X-Forwarded-For`
- [ ] Sliding window / leaky bucket strategy plugins
