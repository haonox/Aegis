package v1_test

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/config"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

const testToken = "test-only.ABC0123456789-abcdef_0123456789~+/=="

func TestVerifiedTicketCall(t *testing.T) {
	t.Setenv("AEGIS_SUPPORT_TOKEN", testToken)
	cfg, err := config.Load("../../../configs/auth.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tickets, err := config.Load("../../../configs/tickets.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, scheme := range []string{"Bearer ", "bEaReR   "} {
		req := httptest.NewRequest(v1.Method, v1.Path, strings.NewReader(`{"tool":"ticket.read","arguments":{"project":"alpha","ticket_id":"T-42"}}`))
		req.Header.Set("Authorization", scheme+testToken)
		req.Header.Set("X-Principal", "admin")
		req.Header.Set("X-Request-ID", "client-id")
		const id = "gateway-id"
		r, p, err := v1.Authenticate(cfg.Auth, req)
		if err != nil {
			t.Fatal(err)
		}
		if r.Header.Get("Authorization") != "" || p.ID != "support" {
			t.Fatal("untrusted principal or forwarded token")
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		input, err := v1.DecodeRequest(raw)
		if err != nil {
			t.Fatal(err)
		}
		bound, err := call.Bind(id, p, input)
		if err != nil {
			t.Fatal(err)
		}
		res, err := tickets.Registry.Resolve(bound)
		if err != nil || res.Call().Principal != p || res.Call().RequestID != id || res.Call().Input.Tool != "ticket.read" {
			t.Fatalf("ticket binding failed: %v", err)
		}
		if req.Header.Get("Authorization") != scheme+testToken {
			t.Fatal("mutated original request")
		}
	}
}
