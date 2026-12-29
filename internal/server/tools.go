package server

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/haonox/Aegis/internal/audit"
	"github.com/haonox/Aegis/internal/auth"
	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/executor"
	"github.com/haonox/Aegis/internal/gateway"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

type toolHandler struct {
	auth            auth.Authenticator
	records         *audit.Recorder
	gateway         gateway.Gateway
	executor        *executor.Executor
	maxRequestBytes int64
}

func (h toolHandler) handle(w http.ResponseWriter, r *http.Request) {
	event := audit.Start(rand.Text(), h.gateway.Policy.Version())
	defer func() { h.records.Record(event) }()

	response, err := h.invoke(w, r, &event)
	if errors.Is(err, context.Canceled) || errors.Is(r.Context().Err(), context.Canceled) {
		event.ErrorCode = "client_canceled"
		return
	}
	if err != nil {
		response, err = v1.EncodeFailure(event.RequestID, err)
		if err != nil {
			event.HTTPStatus = http.StatusInternalServerError
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
	}
	if response.ErrorCode == call.Unauthenticated {
		w.Header().Set("WWW-Authenticate", `Bearer realm="aegis"`)
	}
	event.ErrorCode = string(response.ErrorCode)
	event.HTTPStatus = response.Status
	w.Header().Set("Content-Type", v1.MediaType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(response.Status)
	n, err := w.Write(response.Body)
	event.WriteFailed = err != nil || n != len(response.Body)
}

func (h toolHandler) invoke(w http.ResponseWriter, request *http.Request, event *audit.Event) (v1.Response, error) {
	r, principal, err := v1.Authenticate(h.auth, request)
	if err != nil {
		return v1.Response{}, err
	}
	event.Principal = principal.ID
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || len(r.Header.Values("Content-Type")) != 1 || mediaType != v1.MediaType ||
		(params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) || len(r.Header.Values("Content-Encoding")) != 0 {
		return v1.Response{}, call.UnsupportedMediaType
	}
	if r.ContentLength > h.maxRequestBytes {
		return v1.Response{}, call.RequestTooLarge
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxRequestBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return v1.Response{}, call.RequestTooLarge
		}
		return v1.Response{}, call.InvalidRequest
	}
	input, err := v1.DecodeRequest(body)
	if err != nil {
		return v1.Response{}, err
	}
	event.Tool = input.Tool
	authorized, decision, err := h.gateway.Authorize(event.RequestID, principal, input)
	event.SetDecision(decision, err)
	if err != nil {
		return v1.Response{}, err
	}
	event.Execution = "failed"
	result, err := h.executor.Execute(r.Context(), authorized)
	if err != nil {
		switch {
		case errors.Is(err, context.Canceled):
			event.Execution = "canceled"
		case errors.Is(err, call.UpstreamTimeout):
			event.Execution = "timed_out"
		}
		return v1.Response{}, err
	}
	event.Execution = "succeeded"
	return v1.EncodeSuccess(result)
}
