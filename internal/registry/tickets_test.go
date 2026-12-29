package registry_test

import (
	"testing"

	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/config"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

// Exercise the contract up to the policy boundary. Registration alone
// must not decide whether a project or operation is authorized.
func TestTicketContract(t *testing.T) {
	cfg, err := config.Load("../../configs/tickets.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Registry.Len() != 2 {
		t.Fatalf("expected two ticket tools, got %d", cfg.Registry.Len())
	}
	const read = "http://127.0.0.1:9091/tickets/read"
	const remove = "http://127.0.0.1:9091/tickets/delete"
	for _, tc := range []struct {
		body    string
		target  string
		wantErr error
	}{
		{`{"tool":"ticket.read","arguments":{"project":"alpha","ticket_id":"T-42"}}`, read, nil},
		{`{"tool":"ticket.read","arguments":{"project":"beta","ticket_id":"T-42"}}`, read, nil},
		{`{"tool":"ticket.delete","arguments":{"project":"alpha","ticket_id":"T-42"}}`, remove, nil},
		{`{"tool":"ticket.create","arguments":{}}`, "", call.ToolNotFound},
		{`{"tool":"ticket.read","arguments":{"project":"alpha","ticket_id":42}}`, "", call.InvalidArguments},
		{`{"tool":"ticket.delete","arguments":{"project":"alpha"}}`, "", call.InvalidArguments},
		{`{"tool":"ticket.read","arguments":{"project":"alpha","ticket_id":"T-42","url":"http://example.com"}}`, "", call.InvalidArguments},
	} {
		input, err := v1.DecodeRequest([]byte(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		bound, err := call.Bind("req_01", call.Principal{ID: "support"}, input)
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := cfg.Registry.Resolve(bound)
		if err != tc.wantErr || resolved.Target() != tc.target {
			t.Errorf("resolve %s: target %q, error %v", tc.body, resolved.Target(), err)
		}
		if err != nil {
			resp, encodeErr := v1.EncodeFailure(bound.RequestID, err)
			wantStatus := 422
			if tc.wantErr == call.ToolNotFound {
				wantStatus = 404
			}
			if encodeErr != nil || resp.Status != wantStatus {
				t.Errorf("response %d, error %v", resp.Status, encodeErr)
			}
		}
	}
}
