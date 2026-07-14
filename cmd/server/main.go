// Command server is the HTTP entrypoint for the distributed API rate limiter.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nonvegetable/api-rate-limiter/internal/config"
	"github.com/nonvegetable/api-rate-limiter/internal/limiter"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	rl, err := limiter.New(ctx, limiter.Options{
		MaxTokens:  cfg.DefaultMaxTokens,
		RefillRate: cfg.DefaultRefillRate,
		RedisAddr:  cfg.RedisAddr,
		Password:   cfg.RedisPassword,
		DB:         cfg.RedisDB,
		KeyTTL:     cfg.RedisKeyTTL,
		Whitelist:  cfg.WhitelistIPs,
	})
	cancel()
	if err != nil {
		log.Fatalf("rate limiter init failed: %v", err)
	}
	defer func() {
		if cerr := rl.Close(); cerr != nil {
			log.Printf("redis close: %v", cerr)
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	handler := rl.Middleware(limiter.MiddlewareConfig{
		TierHeader: cfg.TierHeader,
	}, mux)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		// Cap request header size to reduce memory-abuse risk.
		MaxHeaderBytes: 1 << 20, // 1 MiB
	}

	// Graceful shutdown on SIGINT / SIGTERM.
	go func() {
		log.Printf("distributed rate limiter listening on http://localhost%s", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Printf("shutting down (timeout %s)...", cfg.ShutdownTimeout)
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
		os.Exit(1)
	}
	log.Println("server stopped cleanly")
}
