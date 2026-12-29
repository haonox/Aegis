package audit_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/haonox/Aegis/internal/audit"
	"github.com/haonox/Aegis/internal/call"
)

func TestDecisionOutcome(t *testing.T) {
	for _, tc := range []struct {
		decision call.Decision
		err      error
		want     string
	}{
		{call.Decision{}, call.ToolNotFound, "not_evaluated"},
		{call.Decision{PolicyVersion: "v1", Allowed: true}, nil, "allow"},
		{call.Decision{PolicyVersion: "v1"}, fmt.Errorf("wrapped: %w", call.PermissionDenied), "deny"},
		{call.Decision{PolicyVersion: "v1", Reason: "evaluation_error"}, call.InternalError, "error"},
	} {
		e := audit.Start("req", "v1")
		e.SetDecision(tc.decision, tc.err)
		if e.Decision != tc.want || e.PolicyVersion != "v1" || e.Reason != tc.decision.Reason || e.Execution != "not_started" {
			t.Errorf("want %s before execution, got %+v", tc.want, e)
		}
	}
}

func TestConcurrentRecords(t *testing.T) {
	var buf bytes.Buffer
	r := audit.New(&buf, slog.New(slog.DiscardHandler))
	const count = 500
	var group sync.WaitGroup
	for i := range count {
		group.Go(func() {
			e := audit.Start(fmt.Sprintf("req-%d", i), "v1")
			e.SetDecision(call.Decision{PolicyVersion: "v1", Reason: "default_deny"}, call.PermissionDenied)
			e.HTTPStatus = 403
			e.ErrorCode = string(call.PermissionDenied)
			r.Record(e)
		})
	}
	group.Wait()
	if bytes.Count(buf.Bytes(), []byte{'\n'}) != count {
		t.Fatal("wrong number of JSON lines")
	}
	seen := make(map[string]bool)
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte{'\n'}) {
		var event audit.Event
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatal(err)
		}
		if event.Timestamp.IsZero() || event.DurationUS < 0 || seen[event.RequestID] || event.Decision != "deny" || event.Execution != "not_started" || event.HTTPStatus != 403 {
			t.Fatalf("bad or duplicate record: %+v", event)
		}
		seen[event.RequestID] = true
	}
}

type brokenWriter struct{ short bool }

func (w brokenWriter) Write(p []byte) (int, error) {
	if w.short {
		return len(p) - 1, nil
	}
	return 0, errors.New("private writer detail")
}

func TestWriteFailure(t *testing.T) {
	for _, short := range []bool{false, true} {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelError}))
		r := audit.New(brokenWriter{short}, logger)
		e := audit.Start("req", "v1")
		e.Execution = "succeeded"
		e.ErrorCode = ""
		e.HTTPStatus = 200
		r.Record(e)
		var fallback struct {
			Level string      `json:"level"`
			Event audit.Event `json:"audit_event"`
		}
		if err := json.Unmarshal(logs.Bytes(), &fallback); err != nil {
			t.Fatal(err)
		}
		if fallback.Level != "ERROR" || fallback.Event.RequestID != "req" || fallback.Event.Execution != "succeeded" || strings.Contains(logs.String(), "private writer detail") {
			t.Fatal("fallback lost the sanitized event or exposed a raw error")
		}
	}
}

func BenchmarkRecord(b *testing.B) {
	r := audit.New(io.Discard, slog.New(slog.DiscardHandler))
	b.ReportAllocs()
	for b.Loop() {
		e := audit.Start("req_01", "tickets-v1")
		e.Principal, e.Tool = "support", "ticket.read"
		e.SetDecision(call.Decision{Allowed: true, RuleID: "support-read-alpha", Reason: "explicit_allow", PolicyVersion: "tickets-v1"}, nil)
		e.HTTPStatus, e.Execution, e.ErrorCode = 200, "succeeded", ""
		r.Record(e)
	}
}
