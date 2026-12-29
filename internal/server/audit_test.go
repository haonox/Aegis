package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/haonox/Aegis/internal/audit"
	"github.com/haonox/Aegis/internal/executor"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

// Receive the actual JSON line even if the HTTP client disconnects first.
type auditStream chan string

func newAuditStream(t *testing.T) auditStream {
	t.Helper()
	stream := make(auditStream, 64)
	t.Cleanup(func() {
		if len(stream) != 0 {
			t.Errorf("unexpected audit records: %d", len(stream))
		}
	})
	return stream
}

func (s auditStream) Write(p []byte) (int, error) {
	s <- string(p)
	return len(p), nil
}

func (s auditStream) next(t *testing.T) audit.Event {
	t.Helper()
	var raw string
	select {
	case raw = <-s:
	case <-time.After(2 * time.Second):
		t.Fatal("missing audit event")
	}
	if strings.Count(raw, "\n") != 1 || !strings.HasSuffix(raw, "\n") {
		t.Fatal("expected exactly one JSON line")
	}
	for _, secret := range []string{agentToken, toolToken, "admin", "spoof", "T-42", "9007199254740993", "private-error", "/tickets/read", "127.0.0.1", "project=other", "agent=true", `"arguments":`, "ticket_id", "beta"} {
		if strings.Contains(raw, secret) {
			t.Fatal("audit contains a credential or private request/response data")
		}
	}
	var e audit.Event
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		t.Fatal(err)
	}
	if e.Timestamp.IsZero() || e.DurationUS < 0 || e.RequestID == "" || e.PolicyVersion != "tickets-v1" || e.WriteFailed {
		t.Fatalf("invalid audit metadata: %+v", e)
	}
	return e
}

func checkAudit(t *testing.T, e audit.Event, name string, status int, id, code string) {
	t.Helper()
	if e.RequestID != id || e.HTTPStatus != status || e.ErrorCode != code {
		t.Fatalf("response mismatch: %+v", e)
	}
	wantPrincipal := "support"
	if status == 401 {
		wantPrincipal = ""
	}
	var tool, reason, rule string
	decision, execution := "not_evaluated", "not_started"
	switch name {
	case "allowed":
		tool, decision, reason, rule, execution = "ticket.read", "allow", "explicit_allow", "support-read-alpha", "succeeded"
	case "cross-project":
		tool, decision, reason = "ticket.read", "deny", "default_deny"
	case "delete":
		tool, decision, reason, rule = "ticket.delete", "deny", "explicit_deny", "support-no-delete"
	case "policy failure":
		tool, decision, reason = "ticket.read", "error", "invalid_snapshot"
	case "unknown":
		tool = "ticket.write"
	case "invalid arguments":
		tool = "ticket.read"
	}
	if e.Principal != wantPrincipal || string(e.Tool) != tool || e.Decision != decision || e.Execution != execution || e.Reason != reason || e.RuleID != rule {
		t.Fatalf("unexpected audit record for %s: %+v", name, e)
	}
	t.Logf("audit decision=%s execution=%s", e.Decision, e.Execution)
}

type failResponse struct{ *httptest.ResponseRecorder }

func (failResponse) Write([]byte) (int, error) { return 0, errors.New("private response error") }

func TestAuditScopeAndWriteFailure(t *testing.T) {
	cfg := toolConfig(t, "http://127.0.0.1:9091")
	exec := executor.New(cfg)
	defer exec.CloseIdleConnections()
	var out bytes.Buffer
	h := routes(cfg, exec, audit.New(&out, slog.New(slog.DiscardHandler)))
	for _, url := range []string{"/healthz", "/unknown", v1.Path} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", url, nil))
	}
	if out.Len() != 0 {
		t.Fatal("unexpected non-tool audit record")
	}
	req := httptest.NewRequest("POST", v1.Path, nil)
	h.ServeHTTP(failResponse{httptest.NewRecorder()}, req)
	var e audit.Event
	if err := json.Unmarshal(out.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	if !e.WriteFailed || e.ErrorCode != "unauthenticated" || e.HTTPStatus != 401 || strings.Contains(out.String(), "private response error") {
		t.Fatalf("write failure lost authentication outcome: %+v", e)
	}
}

func TestAuditSinkFailureDoesNotReplay(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, "null")
	}))
	defer up.Close()
	cfg := toolConfig(t, up.URL)
	exec := executor.New(cfg)
	defer exec.CloseIdleConnections()
	out := httptest.NewRecorder()
	req := httptest.NewRequest("POST", v1.Path, strings.NewReader(readBody))
	req.Header.Set("Content-Type", v1.MediaType)
	req.Header.Set("Authorization", "Bearer "+agentToken)
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	h := routes(cfg, exec, audit.New(failResponse{httptest.NewRecorder()}, logger))
	h.ServeHTTP(out, req)
	if out.Code != 200 || calls.Load() != 1 || !strings.Contains(logs.String(), `"execution":"succeeded"`) {
		t.Fatalf("sink failure affected execution: status %d, calls %d", out.Code, calls.Load())
	}
}
