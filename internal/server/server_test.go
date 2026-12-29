package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/haonox/Aegis/internal/audit"
	"github.com/haonox/Aegis/internal/config"
	"github.com/haonox/Aegis/internal/executor"
)

func defaultHandler(t testing.TB) http.Handler {
	t.Helper()
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	exec := executor.New(cfg)
	t.Cleanup(exec.CloseIdleConnections)
	return routes(cfg, exec, audit.New(io.Discard, slog.New(slog.DiscardHandler)))
}

func TestRoutes(t *testing.T) {
	handler := defaultHandler(t)
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/healthz", http.StatusOK},
		{"POST", "/healthz", http.StatusMethodNotAllowed},
		{"GET", "/", http.StatusNotFound},
		{"POST", "/tools/call", http.StatusNotFound},
		{"POST", "/v1/tools/call", http.StatusUnauthorized},
		{"GET", "/v1/tools/call", http.StatusMethodNotAllowed},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			if tc.status == http.StatusOK {
				if w.Header().Get("Content-Type") != "application/json" || w.Body.String() != "{\"status\":\"ok\"}\n" {
					t.Fatalf("unexpected response %v %q", w.Header(), w.Body)
				}
			}
		})
	}
}

func listen(t testing.TB) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

func TestListenerFailure(t *testing.T) {
	ln := listen(t)
	ln.Close()
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	if err := Run(t.Context(), ln, cfg, slog.New(slog.DiscardHandler), io.Discard); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("expected listener failure, got %v", err)
	}
}

func TestShutdown(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		wantErr error
	}{
		{"drain", 3 * time.Second, nil},
		{"force close", 20 * time.Millisecond, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ln := listen(t)
			shuttingDown := make(chan struct{})
			srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Begin shutdown only once this request is in flight.
				cancel()
				if tc.wantErr != nil {
					<-r.Context().Done()
					return
				}
				<-shuttingDown
				io.WriteString(w, "complete")
			})}
			srv.RegisterOnShutdown(func() { close(shuttingDown) })
			done := make(chan error, 1)
			go func() { done <- serve(ctx, srv, ln, tc.timeout) }()

			client := http.Client{Timeout: 5 * time.Second}
			resp, err := client.Get("http://" + ln.Addr().String())
			if err == nil {
				defer resp.Body.Close()
			}
			if tc.wantErr == nil {
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(resp.Body)
				if err != nil || string(body) != "complete" {
					t.Fatalf("incomplete response %q, err = %v", body, err)
				}
			} else if err == nil {
				t.Fatal("expected forced disconnect")
			}

			select {
			case err := <-done:
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("shutdown error = %v, want %v", err, tc.wantErr)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("shutdown stalled")
			}
		})
	}
}

func BenchmarkHealth(b *testing.B) {
	handler := defaultHandler(b)
	req := httptest.NewRequest("GET", "/healthz", nil)
	b.ReportAllocs()
	for b.Loop() {
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
}
