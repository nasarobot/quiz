// Command server is the quiz backend: REST API and WebSocket endpoint.
//
// main only wires things together: config → database pool → routes → HTTP server.
// Business logic lives in the internal/<feature> packages.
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

	"quiz/internal/auth"
	"quiz/internal/config"
	"quiz/internal/db"
	"quiz/internal/dbwriter"
	"quiz/internal/httpx"
	"quiz/internal/quiz"
	"quiz/internal/session"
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

	// The answer writer gets its own context, not ctx: on Ctrl+C it must keep running until the
	// hubs have stopped submitting, then do its final flush.
	writerCtx, stopWriter := context.WithCancel(context.Background())
	defer stopWriter()
	answerWriter := dbwriter.New(pool)
	go answerWriter.Run(writerCtx)

	tokens := auth.NewTokens(cfg.JWTSecret)
	authService, err := auth.NewService(pool, tokens)
	if err != nil {
		return err
	}
	authHandler := auth.NewHandler(authService)
	quizHandler := quiz.NewHandler(quiz.NewService(pool))
	sessionHandler := session.NewHandler(session.NewService(pool))

	// Live sessions. The registry (and every hub it starts) gets its own context too, cancelled
	// during shutdown before the answer writer's, so the hubs stop submitting answers first.
	registryCtx, stopRegistry := context.WithCancel(context.Background())
	defer stopRegistry()
	registry := session.NewRegistry(pool, answerWriter.Submit)
	go registry.Run(registryCtx)
	wsHandler := session.NewWSHandler(pool, registry, tokens)

	// Routes (docs/rest-api.md → Endpoint summary). Patterns are "METHOD /path"; ServeMux
	// answers 405 for a known path with the wrong method and 404 for an unknown path.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", handleHealth)
	mux.HandleFunc("POST /api/auth/signup", authHandler.Signup)
	mux.HandleFunc("POST /api/auth/login", authHandler.Login)
	mux.HandleFunc("GET /api/auth/me", auth.Require(tokens, authHandler.Me))

	mux.HandleFunc("GET /api/quizzes", auth.Require(tokens, quizHandler.List))
	mux.HandleFunc("POST /api/quizzes", auth.Require(tokens, quizHandler.Create))
	mux.HandleFunc("GET /api/quizzes/{id}", auth.Require(tokens, quizHandler.Get))
	mux.HandleFunc("PUT /api/quizzes/{id}", auth.Require(tokens, quizHandler.Update))
	mux.HandleFunc("DELETE /api/quizzes/{id}", auth.Require(tokens, quizHandler.Delete))

	mux.HandleFunc("POST /api/quizzes/{id}/sessions", auth.Require(tokens, sessionHandler.Create))
	mux.HandleFunc("GET /api/sessions", auth.Require(tokens, sessionHandler.List))
	mux.HandleFunc("GET /api/sessions/{id}", auth.Require(tokens, sessionHandler.Get))
	mux.HandleFunc("POST /api/sessions/{id}/questions/{question_id}/invalidate",
		auth.Require(tokens, sessionHandler.Invalidate))

	// WebSocket (docs/ws-protocol.md). No auth middleware: identity is the first message.
	mux.HandleFunc("GET /ws", wsHandler.Connect)

	// Single-service deploys (Render): also serve the built frontend, so the page, /api and /ws
	// share one origin without a separate web server. "GET /" matches only what no route above
	// matches. Locally nginx or Vite serves the frontend and STATIC_DIR is unset.
	if cfg.StaticDir != "" {
		mux.Handle("GET /", httpx.SPA(cfg.StaticDir))
		log.Printf("serving frontend from %s", cfg.StaticDir)
	}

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

	// Shutdown, in order, so each step only stops things nothing still needs:
	// 1. Stop accepting new requests and wait for in-flight REST requests to finish.
	//    (Shutdown does not wait for WebSocket connections: once upgraded they are no longer
	//    HTTP requests as far as the server is concerned.)
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	shutdownErr := srv.Shutdown(shutdownCtx)

	// 2. Stop every hub; each closes its connections. Wait until all have exited.
	stopRegistry()
	<-registry.Done()
	log.Println("live sessions stopped")

	// 3. Let the answer writer flush what it holds. The deferred pool.Close() runs after this
	//    returns, once nothing is using the database.
	stopWriter()
	<-answerWriter.Done()
	log.Println("answer writer flushed")

	return shutdownErr
}

// handleHealth reports that the server is up (see docs/rest-api.md).
func handleHealth(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
