package v1

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/haonox/Aegis/internal/call"
)

// Response is ready for the HTTP adapter to send as application/json.
type Response struct {
	Status    int
	ErrorCode call.Code
	Body      []byte
}

func EncodeSuccess(result call.Result) (Response, error) {
	if strings.TrimSpace(result.RequestID) == "" {
		return Response{}, call.InternalError
	}
	body, err := json.Marshal(struct {
		RequestID string `json:"request_id"`
		Result    any    `json:"result"`
	}{result.RequestID, result.Value})
	if err != nil {
		return Response{}, call.InternalError
	}
	return Response{Status: http.StatusOK, Body: body}, nil
}

type publicError struct {
	Code    call.Code `json:"code"`
	Message string    `json:"message"`
}

var failures = map[call.Code]struct {
	status  int
	message string
}{
	call.InvalidRequest:       {http.StatusBadRequest, "invalid request"},
	call.Unauthenticated:      {http.StatusUnauthorized, "authentication required"},
	call.PermissionDenied:     {http.StatusForbidden, "permission denied"},
	call.ToolNotFound:         {http.StatusNotFound, "tool not found"},
	call.RequestTooLarge:      {http.StatusRequestEntityTooLarge, "request too large"},
	call.UnsupportedMediaType: {http.StatusUnsupportedMediaType, "unsupported media type"},
	call.InvalidArguments:     {http.StatusUnprocessableEntity, "invalid tool arguments"},
	call.InternalError:        {http.StatusInternalServerError, "internal error"},
	call.UpstreamError:        {http.StatusBadGateway, "upstream error"},
	call.UpstreamTimeout:      {http.StatusGatewayTimeout, "upstream timeout"},
}

func errorCode(cause error) call.Code {
	var code call.Code
	if errors.As(cause, &code) {
		if _, ok := failures[code]; ok {
			return code
		}
	}
	return call.InternalError
}

// EncodeFailure exposes only known codes and static messages. Wrapped errors
// may include private details that must never reach the caller.
func EncodeFailure(requestID string, cause error) (Response, error) {
	if strings.TrimSpace(requestID) == "" {
		return Response{}, call.InternalError
	}
	code := errorCode(cause)
	spec := failures[code]
	body, err := json.Marshal(struct {
		RequestID string      `json:"request_id"`
		Error     publicError `json:"error"`
	}{requestID, publicError{code, spec.message}})
	if err != nil {
		return Response{}, call.InternalError
	}
	return Response{Status: spec.status, ErrorCode: code, Body: body}, nil
}
