# syntax=docker/dockerfile:1

# -----------------------------------------------------------------------------
# Stage 1: build a static, stripped Linux binary
# -----------------------------------------------------------------------------
FROM golang:1.26-alpine AS builder

RUN apk add --no-cache ca-certificates git tzdata

WORKDIR /src

# Cache module downloads independently of source changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Produce a fully static binary (no libc dependency) for the distroless/scratch runtime.
ENV CGO_ENABLED=0 \
    GOOS=linux \
    GOARCH=amd64

RUN go build \
    -trimpath \
    -ldflags="-s -w -extldflags '-static'" \
    -o /out/api-rate-limiter \
    ./cmd/server

# -----------------------------------------------------------------------------
# Stage 2: minimal non-root runtime image
# -----------------------------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot

# Distroless includes CA certs; copy timezone data for correct logs if needed.
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=builder /out/api-rate-limiter /api-rate-limiter

# Document the default listen port (override via HTTP_ADDR).
EXPOSE 8080

USER nonroot:nonroot

ENTRYPOINT ["/api-rate-limiter"]
