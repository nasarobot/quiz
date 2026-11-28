// Command server is the quiz backend: REST API and (later) WebSocket endpoint.
//
// main only wires things together: config → database pool → routes → HTTP server.
// Business logic lives in the internal/<feature> packages.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"quiz/internal/config"
	"quiz/internal/db"
)

const (
	startupTimeout  = 10 * time.Second // max time to connect to the database at startup
	shutdownTimeout = 10 * time.Second // max time to let in-flight requests finish
)

func main() {
	// run holds the real logic and returns an error instead of exiting, so that deferred
	// cleanup (closing the pool) always happens. main just logs and sets the exit code.
	if err := run(); err != nil {
		log.Printf("server error: %v", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// ctx is cancelled when the process receives Ctrl+C (SIGINT) or `docker stop` (SIGTERM).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	pool, err := db.NewPool(startCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	log.Println("database pool ready")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", handleHealth)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// ListenAndServe blocks, so it runs in its own goroutine. Its result is sent on a buffered
	// channel (size 1) so the goroutine can always finish, even if nobody reads the result.
	serverErr := make(chan error, 1)
	go func() {
		log.Printf("listening on :%s", cfg.Port)
		serverErr <- srv.ListenAndServe()
	}()

	// Wait for whichever happens first: the server fails, or a shutdown signal arrives.
	select {
	case err := <-serverErr:
		// http.ErrServerClosed is the normal result of Shutdown, not a failure.
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		log.Println("shutting down")
	}

	// Stop accepting new requests and wait for in-flight ones to finish. The deferred
	// pool.Close() then runs after this returns, once no handler is using the database.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	return srv.Shutdown(shutdownCtx)
}

// handleHealth reports that the server is up (see docs/rest-api.md).
func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
