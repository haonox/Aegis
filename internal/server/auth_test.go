package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/haonox/Aegis/internal/audit"
	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/config"
	"github.com/haonox/Aegis/internal/executor"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

const testToken = "test-only.ABC0123456789-abcdef_0123456789~+/=="

type unreadable struct{ t *testing.T }

func (u unreadable) Read([]byte) (int, error) {
	u.t.Fatal("authentication read the request body")
	return 0, io.EOF
}

func TestRejectBeforeReadingBody(t *testing.T) {
	t.Setenv("AEGIS_SUPPORT_TOKEN", testToken)
	cfg, err := config.Load("../../configs/auth.yaml")
	if err != nil {
		t.Fatal(err)
	}
	exec := executor.New(cfg)
	t.Cleanup(exec.CloseIdleConnections)
	var records bytes.Buffer
	handler := routes(cfg, exec, audit.New(&records, slog.New(slog.DiscardHandler)))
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
		var event audit.Event
		if err := json.Unmarshal(records.Bytes(), &event); err != nil || event.RequestID != body.ID ||
			event.Principal != "" || event.Tool != "" || event.ErrorCode != string(call.Unauthenticated) ||
			strings.Contains(records.String(), testToken) || strings.Contains(records.String(), "admin") {
			t.Fatal("bad authentication audit event or exposed credentials")
		}
		records.Reset()
		want, err := v1.EncodeFailure(body.ID, call.Unauthenticated)
		if err != nil || string(want.Body) != w.Body.String() || strings.Contains(w.Body.String(), testToken) {
			t.Fatal("unexpected or sensitive authentication error response")
		}
	}
}
