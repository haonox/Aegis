package v1

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/haonox/Aegis/internal/call"
)

func TestSuccess(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  string
	}{
		{nil, "null"}, {false, "false"}, {json.Number("9007199254740993"), "9007199254740993"},
		{map[string]string{"status": "open"}, `{"status":"open"}`},
	} {
		resp, err := EncodeSuccess(call.Result{RequestID: "req_01", Value: tc.value})
		if err != nil || resp.Status != 200 || string(resp.Body) != `{"request_id":"req_01","result":`+tc.want+`}` {
			t.Fatalf("unexpected response %d %s, err %v", resp.Status, resp.Body, err)
		}
	}
}

func TestFailure(t *testing.T) {
	for _, tc := range []struct {
		cause  error
		status int
		code   string
	}{
		{call.InvalidRequest, 400, "invalid_request"},
		{call.Unauthenticated, 401, "unauthenticated"},
		{fmt.Errorf("secret: %w", call.PermissionDenied), 403, "permission_denied"},
		{call.ToolNotFound, 404, "tool_not_found"},
		{call.RequestTooLarge, 413, "request_too_large"},
		{call.UnsupportedMediaType, 415, "unsupported_media_type"},
		{call.InvalidArguments, 422, "invalid_arguments"},
		{call.InternalError, 500, "internal_error"},
		{call.UpstreamError, 502, "upstream_error"},
		{call.UpstreamTimeout, 504, "upstream_timeout"},
		{call.Code("secret"), 500, "internal_error"},
		{errors.New("secret"), 500, "internal_error"},
		{nil, 500, "internal_error"},
	} {
		resp, err := EncodeFailure("req_02", tc.cause)
		if err != nil || resp.Status != tc.status {
			t.Fatalf("%v: status %d, err %v", tc.cause, resp.Status, err)
		}
		var body struct {
			RequestID string      `json:"request_id"`
			Error     publicError `json:"error"`
		}
		dec := json.NewDecoder(strings.NewReader(string(resp.Body)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil || body.RequestID != "req_02" || string(body.Error.Code) != tc.code || body.Error.Message == "" || strings.Contains(string(resp.Body), "secret") {
			t.Errorf("%v: unexpected body %s, err %v", tc.cause, resp.Body, err)
		}
	}
}

func TestEncodingErrors(t *testing.T) {
	for _, result := range []call.Result{{}, {RequestID: "req", Value: make(chan int)}} {
		if _, err := EncodeSuccess(result); err != call.InternalError {
			t.Errorf("EncodeSuccess error = %v", err)
		}
	}
	if _, err := EncodeFailure("", call.PermissionDenied); err != call.InternalError {
		t.Errorf("EncodeFailure error = %v", err)
	}
}
