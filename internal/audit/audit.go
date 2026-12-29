// Package audit writes one structured completion event per tool call.
package audit

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/haonox/Aegis/internal/call"
)

// Event is a field allowlist. Never add a raw request, result or error here.
type Event struct {
	Timestamp     time.Time     `json:"timestamp"`
	RequestID     string        `json:"request_id"`
	Principal     string        `json:"principal"`
	Tool          call.ToolName `json:"tool"`
	PolicyVersion string        `json:"policy_version"`
	Decision      string        `json:"decision"`
	RuleID        string        `json:"rule_id"`
	Reason        string        `json:"reason"`
	Execution     string        `json:"execution"`
	ErrorCode     string        `json:"error_code"`
	HTTPStatus    int           `json:"http_status"`
	DurationUS    int64         `json:"duration_us"`
	WriteFailed   bool          `json:"response_write_failed,omitempty"`
}

// Start records only trusted metadata. Early failures have no policy decision.
func Start(id, version string) Event {
	return Event{
		Timestamp:     time.Now(),
		RequestID:     id,
		PolicyVersion: version,
		Decision:      "not_evaluated",
		Execution:     "not_started",
		// Also fail closed in the event of a panic before a response is ready.
		ErrorCode: string(call.InternalError),
	}
}

// SetDecision keeps authorization independent from the later execution result.
func (e *Event) SetDecision(d call.Decision, err error) {
	if d.PolicyVersion == "" {
		return
	}
	e.PolicyVersion, e.RuleID, e.Reason = d.PolicyVersion, d.RuleID, d.Reason
	switch {
	case d.Allowed && err == nil:
		e.Decision = "allow"
	case errors.Is(err, call.PermissionDenied):
		e.Decision = "deny"
	default:
		e.Decision = "error"
	}
}

// Recorder serializes complete JSON lines independently of the application
// logger's level. No background queue survives a graceful shutdown.
type Recorder struct {
	mu     sync.Mutex
	out    io.Writer
	logger *slog.Logger
}

func New(out io.Writer, logger *slog.Logger) *Recorder {
	return &Recorder{out: out, logger: logger}
}

// Record computes the duration before waiting for output. A failed write
// cannot undo an upstream side effect. Report the same safe event separately.
func (r *Recorder) Record(e Event) {
	e.DurationUS = time.Since(e.Timestamp).Microseconds()
	e.Timestamp = e.Timestamp.UTC()
	line, err := json.Marshal(e)
	if err == nil {
		line = append(line, '\n')
		r.mu.Lock()
		n, writeErr := r.out.Write(line)
		r.mu.Unlock()
		if writeErr == nil && n == len(line) {
			return
		}
	}
	r.logger.Error("audit write failed", "audit_event", e)
}
