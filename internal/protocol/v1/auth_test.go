package v1_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/haonox/Aegis/internal/auth"
	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/config"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

const testToken = "test-only.ABC0123456789-abcdef_0123456789~+/=="

type unreadable struct{ t *testing.T }

func (u unreadable) Read([]byte) (int, error) {
	u.t.Fatal("authentication read the request body")
	return 0, io.EOF
}

func TestRejectBeforeReadingBody(t *testing.T) {
	a, err := auth.New(map[string]string{"support": testToken})
	if err != nil {
		t.Fatal(err)
	}
	handler := v1.RequireAuth(a, func(http.ResponseWriter, *http.Request, string, call.Principal) {
		t.Fatal("unauthenticated request reached next handler")
	})
	const valid = "Bearer " + testToken
	ids := make(map[string]bool)
	for _, headers := range [][]string{
		nil, {""}, {"Bearer"}, {"Bearer "}, {"Basic " + testToken}, {"Bearer\t" + testToken},
		{"Bearer " + strings.ToLower(testToken)}, {valid + " extra"}, {valid + ", " + valid},
		{valid, valid}, {"", valid}, {valid, "Bearer unknown"},
	} {
		req := httptest.NewRequest(v1.Method, v1.Path+"?access_token="+testToken, unreadable{t})
		req.Header.Set("X-Request-ID", "client-id")
		req.Header.Set("X-Principal", "admin")
		req.AddCookie(&http.Cookie{Name: "token", Value: testToken})
		for _, h := range headers {
			req.Header.Add("Authorization", h)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") != `Bearer realm="aegis"` ||
			w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != v1.MediaType {
			t.Fatalf("unexpected auth failure: %d, %v", w.Code, w.Header())
		}
		var body struct {
			ID string `json:"request_id"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.ID == "" || body.ID == "client-id" || ids[body.ID] {
			t.Fatalf("missing or reused gateway request ID: %v", err)
		}
		ids[body.ID] = true
		want, err := v1.EncodeFailure(body.ID, call.Unauthenticated)
		if err != nil || string(want.Body) != w.Body.String() || strings.Contains(w.Body.String(), testToken) {
			t.Fatal("unexpected or sensitive authentication error response")
		}
	}
}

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
	handler := v1.RequireAuth(cfg.Auth, func(w http.ResponseWriter, r *http.Request, id string, p call.Principal) {
		if r.Header.Get("Authorization") != "" || id == "" || id == "client-id" || p.ID != "support" {
			t.Fatal("untrusted metadata, missing request ID or forwarded token")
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
		// Stop at the policy boundary. Never contact a tool in this test.
		w.WriteHeader(http.StatusNoContent)
	})
	for _, scheme := range []string{"Bearer ", "bEaReR   "} {
		req := httptest.NewRequest(v1.Method, v1.Path, strings.NewReader(`{"tool":"ticket.read","arguments":{"project":"alpha","ticket_id":"T-42"}}`))
		req.Header.Set("Authorization", scheme+testToken)
		req.Header.Set("X-Principal", "admin")
		req.Header.Set("X-Request-ID", "client-id")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 204 || req.Header.Get("Authorization") != scheme+testToken {
			t.Fatalf("handler returned %d or mutated original request", w.Code)
		}
	}
}
