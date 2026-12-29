// Package server owns the gateway's HTTP routes and graceful shutdown.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/haonox/Aegis/internal/audit"
	"github.com/haonox/Aegis/internal/config"
	"github.com/haonox/Aegis/internal/executor"
	"github.com/haonox/Aegis/internal/gateway"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

func routes(cfg config.Config, exec *executor.Executor, records *audit.Recorder) http.Handler {
	mux := http.NewServeMux()
	tools := toolHandler{
		auth:            cfg.Auth,
		records:         records,
		gateway:         gateway.Gateway{Registry: cfg.Registry, Policy: cfg.Policy},
		executor:        exec,
		maxRequestBytes: cfg.Server.MaxRequestBytes,
	}
	mux.HandleFunc(v1.Method+" "+v1.Path, tools.handle)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "{\"status\":\"ok\"}\n")
	})
	return mux
}

// Run serves until cancellation or a listener error. It owns ln.
func Run(ctx context.Context, ln net.Listener, cfg config.Config, logger *slog.Logger, auditOut io.Writer) error {
	exec := executor.New(cfg)
	defer exec.CloseIdleConnections()
	srv := &http.Server{
		Handler:           routes(cfg, exec, audit.New(auditOut, logger)),
		ReadHeaderTimeout: cfg.Server.ReadHeaderTimeout,
		ReadTimeout:       cfg.Server.ReadTimeout,
		WriteTimeout:      cfg.Server.WriteTimeout,
		IdleTimeout:       cfg.Server.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	logger.Info("listening", "address", ln.Addr().String())
	return serve(ctx, srv, ln, cfg.Server.ShutdownTimeout)
}

func serve(ctx context.Context, srv *http.Server, ln net.Listener, timeout time.Duration) error {
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ln)
	}()

	select {
	case err := <-done:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		// The parent is already canceled. Give in-flight requests their own deadline.
		drain, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := srv.Shutdown(drain); err != nil {
			srv.Close()
			return fmt.Errorf("shutdown HTTP: %w", err)
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	}
}
