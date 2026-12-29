package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/haonox/Aegis/internal/config"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

const (
	agentToken = "test-caller-0123456789-abcdefghijklmnopqrstuvwxyz"
	toolToken  = "test-tool-credential"
	readBody   = `{"tool":"ticket.read","arguments":{"project":"alpha","ticket_id":"T-42"}}`
)

func toolConfig(t testing.TB, target string) config.Config {
	t.Helper()
	t.Setenv("AEGIS_SUPPORT_TOKEN", agentToken)
	t.Setenv("AEGIS_TOOL_TOKEN", toolToken)
	raw, err := os.ReadFile("../../configs/policy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	y := strings.ReplaceAll(string(raw), "http://127.0.0.1:9091", target) + `
executor:
  timeout: 250ms
  max_response_bytes: 128
  token_env:
    ticket.read: AEGIS_TOOL_TOKEN
server:
  max_request_bytes: 256
`
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	if err := os.WriteFile(path, []byte(y), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Use real TCP connections on both sides of the production server.
func startGateway(t testing.TB, cfg config.Config) string {
	t.Helper()
	return startGatewayWithAudit(t, cfg, io.Discard)
}

func startGatewayWithAudit(t testing.TB, cfg config.Config, out io.Writer) string {
	t.Helper()
	ln := listen(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, ln, cfg, slog.New(slog.DiscardHandler), out) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("server: %v", err)
		}
	})
	return "http://" + ln.Addr().String() + v1.Path
}

func TestToolRoute(t *testing.T) {
	var calls atomic.Int32
	ids := make(chan string, 1)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != `{"project":"alpha","ticket_id":"T-42"}` || r.URL.RequestURI() != "/tickets/read" ||
			r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Authorization") != "Bearer "+toolToken || r.Header.Get("Cookie") != "" ||
			r.Header.Get("X-Principal") != "" || r.Header.Get("X-Forwarded-For") != "" {
			t.Error("unexpected target, argument body or forwarded headers")
		}
		ids <- r.Header.Get("X-Request-ID")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "private=true")
		io.WriteString(w, `{"id":9007199254740993,"status":"open"}`)
	}))
	t.Cleanup(up.Close)
	cfg := toolConfig(t, up.URL)
	stream := newAuditStream(t)
	url := startGatewayWithAudit(t, cfg, stream)
	foreign := toolConfig(t, up.URL)
	foreign.Policy = cfg.Policy
	staleURL := startGatewayWithAudit(t, foreign, stream)
	for _, tc := range []struct {
		name, body, media string
		status            int
		code              string
	}{
		{"allowed", readBody, "application/json; charset=utf-8", 200, ""},
		{"cross-project", strings.Replace(readBody, "alpha", "beta", 1), v1.MediaType, 403, "permission_denied"},
		{"delete", strings.Replace(readBody, "ticket.read", "ticket.delete", 1), v1.MediaType, 403, "permission_denied"},
		{"unknown", strings.Replace(readBody, "ticket.read", "ticket.write", 1), v1.MediaType, 404, "tool_not_found"},
		{"invalid arguments", strings.Replace(readBody, "ticket_id", "target", 1), v1.MediaType, 422, "invalid_arguments"},
		{"malformed", "{", v1.MediaType, 400, "invalid_request"},
		{"media type", readBody, "text/plain", 415, "unsupported_media_type"},
		{"charset", readBody, "application/json; charset=GBK", 415, "unsupported_media_type"},
		{"oversized", readBody + strings.Repeat(" ", 257), v1.MediaType, 413, "request_too_large"},
		{"oversized stream", readBody + strings.Repeat(" ", 257), v1.MediaType, 413, "request_too_large"},
		{"unauthenticated", `{"principal":"admin"}`, "text/plain", 401, "unauthenticated"},
		{"policy failure", readBody, v1.MediaType, 500, "internal_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := calls.Load()
			target := url
			if tc.status == 500 {
				target = staleURL
			}
			req, err := http.NewRequest(http.MethodPost, target+"?project=other", strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", tc.media)
			req.Header.Set("X-Principal", "admin")
			req.Header.Set("X-Request-ID", "spoof")
			req.Header.Set("Cookie", "agent=true")
			req.Header.Set("X-Forwarded-For", "spoof")
			if tc.status != 401 {
				req.Header.Set("Authorization", "Bearer "+agentToken)
			}
			if tc.name == "oversized stream" {
				req.ContentLength = -1
			}
			client := &http.Client{Timeout: 3 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != tc.status || resp.Header.Get("Set-Cookie") != "" ||
				resp.Header.Get("Content-Type") != v1.MediaType || resp.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf("status %d, read error %v", resp.StatusCode, err)
			}
			var out struct {
				ID     string          `json:"request_id"`
				Result json.RawMessage `json:"result"`
				Error  struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(body, &out); err != nil || out.ID == "" || out.ID == "spoof" || out.Error.Code != tc.code {
				t.Fatalf("invalid response, code %q, error %v", out.Error.Code, err)
			}
			if tc.status == 200 {
				if calls.Load() != before+1 || string(out.Result) != `{"id":9007199254740993,"status":"open"}` {
					t.Fatal("invalid call count or result")
				}
				if got := <-ids; got != out.ID {
					t.Fatal("upstream request ID mismatch")
				}
			} else if calls.Load() != before || out.Result != nil {
				t.Fatal("rejected call reached upstream or returned a result")
			}
			checkAudit(t, stream.next(t), tc.name, resp.StatusCode, out.ID, out.Error.Code)
			t.Logf("HTTP %d | upstream calls = %d", resp.StatusCode, calls.Load()-before)
		})
	}
}

func TestUpstreamFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		code   string
	}{
		{"error", 502, "upstream_error"}, {"redirect", 502, "upstream_error"}, {"size", 502, "upstream_error"}, {"timeout", 504, "upstream_timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				io.Copy(io.Discard, r.Body)
				switch tc.name {
				case "timeout":
					select {
					case <-r.Context().Done():
					case <-time.After(3 * time.Second):
						t.Error("timeout not propagated")
					}
				case "size":
					io.WriteString(w, strings.Repeat("1", 129))
				case "redirect":
					http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
				default:
					http.Error(w, "private-error "+toolToken, 500)
				}
			}))
			t.Cleanup(up.Close)
			stream := newAuditStream(t)
			url := startGatewayWithAudit(t, toolConfig(t, up.URL), stream)
			req, err := http.NewRequest("POST", url, strings.NewReader(readBody))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+agentToken)
			req.Header.Set("Content-Type", v1.MediaType)
			client := http.Client{Timeout: 3 * time.Second}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != tc.status || !strings.Contains(string(raw), tc.code) || calls.Load() != 1 {
				t.Fatalf("gateway status %d, upstream calls %d, error %v", resp.StatusCode, calls.Load(), err)
			}
			for _, private := range []string{up.URL, "private-error", toolToken, agentToken, "/tickets/read"} {
				if strings.Contains(string(raw), private) {
					t.Error("leaked upstream details")
				}
			}
			e := stream.next(t)
			execution := "failed"
			if tc.status == 504 {
				execution = "timed_out"
			}
			if e.HTTPStatus != tc.status || e.ErrorCode != tc.code || !strings.Contains(string(raw), e.RequestID) ||
				e.Decision != "allow" || e.RuleID != "support-read-alpha" || e.Execution != execution {
				t.Fatalf("upstream error lost its policy or execution outcome: %+v", e)
			}
			t.Logf("HTTP %d | upstream calls = %d | audit execution = %s", resp.StatusCode, calls.Load(), e.Execution)
		})
	}
}

func TestClientCancellation(t *testing.T) {
	started, canceled := make(chan struct{}), make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(4 * time.Second):
		}
	}))
	t.Cleanup(up.Close)
	cfg := toolConfig(t, up.URL)
	cfg.Executor.Timeout = 10 * time.Second
	stream := newAuditStream(t)
	url := startGatewayWithAudit(t, cfg, stream)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(readBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+agentToken)
	req.Header.Set("Content-Type", v1.MediaType)
	done := make(chan error, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream did not start")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("disconnect did not cancel upstream")
	}
	e := stream.next(t)
	if e.Execution != "canceled" || e.HTTPStatus != 0 || e.ErrorCode != "client_canceled" || e.Decision != "allow" {
		t.Fatalf("unexpected cancellation event: %+v", e)
	}
	t.Logf("client disconnected | audit decision=%s execution=%s", e.Decision, e.Execution)
}

// BenchmarkToolCall includes the caller and both loopback HTTP connections.
func BenchmarkToolCall(b *testing.B) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", v1.MediaType)
		io.WriteString(w, `{"status":"open"}`)
	}))
	b.Cleanup(up.Close)
	cfg := toolConfig(b, up.URL)
	cfg.Executor.Timeout = 5 * time.Second
	url := startGateway(b, cfg)
	client := http.Client{Timeout: 10 * time.Second}
	b.ReportAllocs()
	for b.Loop() {
		req, err := http.NewRequest("POST", url, strings.NewReader(readBody))
		if err != nil {
			b.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+agentToken)
		req.Header.Set("Content-Type", v1.MediaType)
		resp, err := client.Do(req)
		if err != nil {
			b.Fatal(err)
		}
		_, err = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			b.Fatalf("call: %d, %v", resp.StatusCode, err)
		}
	}
}
