package main

// lifecycle.go — graceful shutdown and readiness.
//
// On SIGTERM (docker stop, compose recreate) the server:
//  1. marks itself draining, so /readyz answers 503 and the front proxy
//     (deploy/Caddyfile) stops picking it;
//  2. keeps serving for SHUTDOWN_DRAIN_DELAY (default 2s) so requests
//     already routed here still land;
//  3. calls http.Server.Shutdown, which closes the listener and waits up to
//     SHUTDOWN_TIMEOUT (default 20s) for in-flight requests to finish;
//  4. only then returns from run(), so deferred cleanup (DB pool close) never
//     races a request that is still being answered.
//
// Before this, ListenAndServe returned as soon as Shutdown was called and
// run() returned with it, so in-flight requests (MCP tool calls included)
// were cut off at every deploy.

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"central-memory/internal/server"
)

// draining is set once shutdown starts; /readyz reports 503 from then on.
var draining atomic.Bool

// durationEnv reads a Go duration ("2s", "500ms") or whole seconds ("2").
func durationEnv(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	if d, err := time.ParseDuration(v); err == nil && d >= 0 {
		return d
	}
	if d, err := time.ParseDuration(v + "s"); err == nil && d >= 0 {
		return d
	}
	return fallback
}

type shutdownConfig struct {
	drainDelay time.Duration
	timeout    time.Duration
}

func shutdownConfigFromEnv() shutdownConfig {
	return shutdownConfig{
		drainDelay: durationEnv("SHUTDOWN_DRAIN_DELAY", 2*time.Second),
		timeout:    durationEnv("SHUTDOWN_TIMEOUT", 20*time.Second),
	}
}

// serveGracefully serves on ln until ctx is cancelled, then drains as
// described above. It returns after every in-flight request finished or the
// timeout passed.
func serveGracefully(ctx context.Context, srv *http.Server, ln net.Listener, cfg shutdownConfig, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	draining.Store(true)
	logger.Info("shutdown_start", "drain_delay_ms", cfg.drainDelay.Milliseconds(),
		"timeout_ms", cfg.timeout.Milliseconds(), "in_flight", server.InFlightRequests())
	if cfg.drainDelay > 0 {
		time.Sleep(cfg.drainDelay)
	}
	shCtx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
	defer cancel()
	start := time.Now()
	err := srv.Shutdown(shCtx)
	<-serveErr // Serve has returned ErrServerClosed
	if err != nil {
		logger.Warn("shutdown_timeout", "err", err.Error(), "in_flight", server.InFlightRequests(),
			"waited_ms", time.Since(start).Milliseconds())
		_ = srv.Close()
		return nil
	}
	logger.Info("shutdown_done", "waited_ms", time.Since(start).Milliseconds())
	return nil
}

// dbPinger is implemented by stores that can check their database.
type dbPinger interface {
	Ping(ctx context.Context) error
}

// readinessCheck returns nil when the server should receive traffic:
// not draining, and (when a database is wired) the database answers
// within 2 seconds.
func readinessCheck(ctx context.Context, db dbPinger) (string, error) {
	if draining.Load() {
		return "draining", errors.New("server is shutting down")
	}
	if db == nil {
		return "no database", nil
	}
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := db.Ping(pctx); err != nil {
		return "database unreachable", err
	}
	return "ok", nil
}
