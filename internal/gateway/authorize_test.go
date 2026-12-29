package gateway_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/config"
	"github.com/haonox/Aegis/internal/gateway"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
	"github.com/haonox/Aegis/internal/registry"
)

func TestTicketAuthorization(t *testing.T) {
	const token = "test-only-token-0123456789-abcdefghi"
	t.Setenv("AEGIS_SUPPORT_TOKEN", token)
	cfg, err := config.Load("../../configs/policy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	g := gateway.Gateway{Registry: cfg.Registry, Policy: cfg.Policy}
	const read = `{"tool":"ticket.read","arguments":{"project":"alpha","ticket_id":"T-42"}}`
	for _, tc := range []struct {
		name, body   string
		status       int
		reason, rule string
	}{
		{"allow", read, 200, "explicit_allow", "support-read-alpha"},
		{"other project", strings.Replace(read, "alpha", "beta", 1), 403, "default_deny", ""},
		{"delete", strings.Replace(read, "ticket.read", "ticket.delete", 1), 403, "explicit_deny", "support-no-delete"},
		{"unknown", strings.Replace(read, "ticket.read", "ticket.unknown", 1), 404, "", ""},
		{"invalid arguments", strings.Replace(read, "ticket_id", "role", 1), 422, "", ""},
		{"unauthenticated", `{"principal":"admin"}`, 401, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			execute := func(res registry.Resolved) {
				calls++
				if res.Target() != "http://127.0.0.1:9091/tickets/read" || res.Principal().ID != "support" {
					t.Fatal("untrusted execution target or principal")
				}
			}
			var decision call.Decision
			h := v1.RequireAuth(cfg.Auth, func(w http.ResponseWriter, r *http.Request, id string, p call.Principal) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}
				input, err := v1.DecodeRequest(body)
				if err != nil {
					t.Fatal(err)
				}
				res, d, err := g.Authorize(id, p, input)
				decision = d
				if err != nil {
					if res.Resolved().Target() != "" || d.Allowed {
						t.Fatal("failure exposed an executable call")
					}
					resp, err := v1.EncodeFailure(id, err)
					if err != nil {
						t.Fatal(err)
					}
					w.WriteHeader(resp.Status)
					w.Write(resp.Body)
					return
				}
				execute(res.Resolved())
				w.WriteHeader(http.StatusOK)
			})
			req := httptest.NewRequest(v1.Method, v1.Path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", v1.MediaType)
			req.Header.Set("X-Principal", "admin")
			if tc.status != 401 {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			wantCalls := 0
			if tc.status == 200 {
				wantCalls = 1
			}
			if w.Code != tc.status || calls != wantCalls || decision.Reason != tc.reason || decision.RuleID != tc.rule {
				t.Fatalf("status=%d calls=%d decision=%+v", w.Code, calls, decision)
			}
			if tc.reason != "" && decision.PolicyVersion != "tickets-v1" {
				t.Fatal("missing policy version")
			}
			for _, private := range []string{"support-read-alpha", "support-no-delete", "tickets-v1", "alpha", "beta", "default_deny", "explicit_deny", token} {
				if strings.Contains(w.Body.String(), private) {
					t.Fatal("response exposed internal policy or credentials")
				}
			}
		})
	}
}

func TestAuthorizationFailureHidesTarget(t *testing.T) {
	t.Setenv("AEGIS_SUPPORT_TOKEN", strings.Repeat("x", 32))
	cfg, err := config.Load("../../configs/policy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	other, err := config.Load("../../configs/tickets.yaml")
	if err != nil {
		t.Fatal(err)
	}
	g := gateway.Gateway{Registry: other.Registry, Policy: cfg.Policy}
	in := call.Input{Tool: "ticket.read", Arguments: map[string]any{"project": "alpha", "ticket_id": "T-42"}}
	for _, tc := range []struct {
		principal string
		want      call.Code
	}{{"", call.Unauthenticated}, {"support", call.InternalError}} {
		res, d, err := g.Authorize("req", call.Principal{ID: tc.principal}, in)
		if err != tc.want || d.Allowed || res.Resolved().Target() != "" {
			t.Fatalf("unexpected authorization: %+v %v", d, err)
		}
	}
}
