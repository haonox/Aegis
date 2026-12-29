package executor_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/config"
	"github.com/haonox/Aegis/internal/executor"
	"github.com/haonox/Aegis/internal/gateway"
	"github.com/haonox/Aegis/internal/policy"
	"github.com/haonox/Aegis/internal/registry"
)

func fixture(t *testing.T, target string, limit int64, timeout time.Duration) (*executor.Executor, gateway.Authorized) {
	t.Helper()
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Executor.Timeout = timeout
	cfg.Executor.MaxResponseBytes = limit
	cfg.Registry, err = registry.New([]registry.Definition{{
		Name: "lookup", Target: target,
		Parameters: map[string]registry.Parameter{"id": {Type: "number", Required: true}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Policy, err = policy.New("v1", []policy.Rule{{ID: "allow-lookup", Principal: "support", Tool: "lookup", Effect: "allow", AllArguments: true}}, cfg.Registry)
	if err != nil {
		t.Fatal(err)
	}
	g := gateway.Gateway{Registry: cfg.Registry, Policy: cfg.Policy}
	in := call.Input{Tool: "lookup", Arguments: map[string]any{"id": json.Number("9007199254740993")}}
	authorized, _, err := g.Authorize("server-id", call.Principal{ID: "support"}, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Arguments["id"] = json.Number("1")
	authorized.Resolved().Call().Input.Arguments["id"] = json.Number("2")
	exec := executor.New(cfg)
	t.Cleanup(exec.CloseIdleConnections)
	return exec, authorized
}

func TestResponses(t *testing.T) {
	const maxBytes = 32
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		stream  bool
		wantErr error
	}{
		{"object", 200, `{"id":9007199254740993}`, false, nil},
		{"array", 201, `[true,false,null]`, false, nil},
		{"null", 200, "null", false, nil},
		{"no content", 204, "", false, nil},
		{"exact limit", 200, strings.Repeat("1", maxBytes), true, nil},
		{"oversized", 200, strings.Repeat("1", maxBytes+1), false, call.UpstreamError},
		{"oversized stream", 200, strings.Repeat("1", maxBytes+1), true, call.UpstreamError},
		{"invalid JSON", 200, "not JSON", false, call.UpstreamError},
		{"invalid UTF8", 200, "\"\xff\"", false, call.UpstreamError},
		{"multiple values", 200, "{}{}", false, call.UpstreamError},
		{"empty", 200, "", false, call.UpstreamError},
		{"redirect", 307, "{}", false, call.UpstreamError},
		{"client error", 401, "upstream-secret", false, call.UpstreamError},
		{"server error", 503, "upstream-secret", false, call.UpstreamError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var count atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count.Add(1)
				data, err := io.ReadAll(r.Body)
				if err != nil || string(data) != `{"id":9007199254740993}` || r.Method != "POST" || r.URL.Path != "/fixed" ||
					r.Header.Get("X-Request-ID") != "server-id" || r.Header.Get("Authorization") != "" {
					t.Error("unexpected request or mutated arguments")
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Location", "/redirected")
				w.WriteHeader(tc.status)
				if tc.stream {
					w.(http.Flusher).Flush()
				}
				io.WriteString(w, tc.body)
			}))
			defer up.Close()
			exec, authorized := fixture(t, up.URL+"/fixed", maxBytes, 2*time.Second)
			result, err := exec.Execute(t.Context(), authorized)
			if err != tc.wantErr || count.Load() != 1 {
				t.Fatalf("error %v, calls %d", err, count.Load())
			}
			if tc.wantErr != nil {
				if result.Value != nil || result.RequestID != "" {
					t.Fatal("upstream failure exposed a result")
				}
				return
			}
			want := tc.body
			if tc.status == 204 {
				want = "null"
			}
			out, err := json.Marshal(result.Value)
			if result.RequestID != "server-id" || err != nil || string(out) != want {
				t.Fatalf("result %+v, error %v", result, err)
			}
		})
	}
}

func TestRejectUnusableCalls(t *testing.T) {
	var count atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { count.Add(1) }))
	defer up.Close()
	exec, ok := fixture(t, up.URL, 1024, time.Second)
	_, foreign := fixture(t, up.URL, 1024, time.Second)
	for _, invalid := range []gateway.Authorized{{}, foreign} {
		if _, err := exec.Execute(t.Context(), invalid); err != call.InternalError {
			t.Fatalf("invalid authorization: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := exec.Execute(ctx, ok); err != context.Canceled {
		t.Fatalf("canceled call: %v", err)
	}
	if count.Load() != 0 {
		t.Fatal("unusable call reached upstream")
	}
}

func TestConnectionFailure(t *testing.T) {
	up := httptest.NewServer(http.NotFoundHandler())
	up.Close()
	exec, authorized := fixture(t, up.URL, 1024, time.Second)
	if _, err := exec.Execute(t.Context(), authorized); err != call.UpstreamError {
		t.Fatalf("connection failure: %v", err)
	}
}

func TestTimeoutDuringBody(t *testing.T) {
	var calls atomic.Int32
	canceled := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, "{")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(3 * time.Second):
			t.Error("upstream was not canceled")
		}
	}))
	defer up.Close()
	exec, authorized := fixture(t, up.URL, 1024, 150*time.Millisecond)
	if _, err := exec.Execute(t.Context(), authorized); err != call.UpstreamTimeout {
		t.Fatalf("expected read timeout, got %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream not canceled after timeout")
	}
	if calls.Load() != 1 {
		t.Fatal("unexpected retry")
	}
}
