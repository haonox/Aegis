package server

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/executor"
	"github.com/haonox/Aegis/internal/gateway"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

type toolHandler struct {
	gateway         gateway.Gateway
	executor        *executor.Executor
	maxRequestBytes int64
}

func (h toolHandler) handle(w http.ResponseWriter, r *http.Request, id string, p call.Principal) {
	response, err := h.invoke(w, r, id, p)
	if errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		response, err = v1.EncodeFailure(id, err)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", v1.MediaType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(response.Status)
	w.Write(response.Body)
}

func (h toolHandler) invoke(w http.ResponseWriter, r *http.Request, id string, p call.Principal) (v1.Response, error) {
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
	authorized, _, err := h.gateway.Authorize(id, p, input)
	if err != nil {
		return v1.Response{}, err
	}
	result, err := h.executor.Execute(r.Context(), authorized)
	if err != nil {
		return v1.Response{}, err
	}
	return v1.EncodeSuccess(result)
}
