package call

import (
	"strings"
	"testing"
)

func TestToolName(t *testing.T) {
	for _, name := range []ToolName{"a", "search_v2", "ticket.read", "team_1.ticket.read", ToolName(strings.Repeat("x", 128))} {
		if !name.Valid() {
			t.Errorf("rejected %q", name)
		}
	}
	for _, name := range []ToolName{"", "X", "_tool", ".a", "a.", "a..b", "a.2b", "a b", "a/b", "a\n", "查询", "https://example.com", ToolName(strings.Repeat("x", 129))} {
		if name.Valid() {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestBind(t *testing.T) {
	input := Input{Tool: "ticket.read", Arguments: map[string]any{"principal": "admin", "request_id": "spoof"}}
	principal := Principal{ID: "support"}
	got, err := Bind("req_01", principal, input)
	if err != nil || got.Principal != principal || got.RequestID != "req_01" || got.Input.Tool != input.Tool {
		t.Fatalf("unexpected call %+v, error %v", got, err)
	}
	for _, tc := range []struct {
		id        string
		principal Principal
		input     Input
		want      Code
	}{
		{" ", principal, input, InternalError},
		{"req", Principal{}, input, Unauthenticated},
		{"req", principal, Input{Tool: input.Tool}, InvalidRequest},
		{"req", principal, Input{Arguments: input.Arguments}, InvalidRequest},
	} {
		if _, err := Bind(tc.id, tc.principal, tc.input); err != tc.want {
			t.Errorf("Bind error = %v, want %v", err, tc.want)
		}
	}
}

func TestZeroDecisionDenies(t *testing.T) {
	var decision Decision
	if decision.Allowed {
		t.Fatal("zero decision allowed execution")
	}
}
