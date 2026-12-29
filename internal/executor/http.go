// Package executor sends authorized tool calls to their fixed HTTP targets.
package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/config"
	"github.com/haonox/Aegis/internal/gateway"
	"github.com/haonox/Aegis/internal/registry"
)

// Executor owns a shared connection pool. Its registry and credential snapshot
// must come from the same configuration as the authorization gateway.
type Executor struct {
	tools     registry.Registry
	cfg       config.Executor
	transport *http.Transport
}

func New(cfg config.Config) *Executor {
	return &Executor{
		tools: cfg.Registry,
		cfg:   cfg.Executor,
		transport: &http.Transport{
			// Dial the configured target directly, ignoring environment proxies.
			Proxy:                  nil,
			DisableCompression:     true,
			MaxIdleConns:           128,
			MaxIdleConnsPerHost:    32,
			IdleConnTimeout:        90 * time.Second,
			MaxResponseHeaderBytes: 64 << 10,
		},
	}
}

func (e *Executor) CloseIdleConnections() { e.transport.CloseIdleConnections() }

// Execute issues one POST with a fresh header set and the validated arguments.
// It never accepts a caller-provided URL, arbitrary headers or a raw body.
func (e *Executor) Execute(ctx context.Context, authorized gateway.Authorized) (call.Result, error) {
	resolved := authorized.Resolved()
	if !e.tools.Owns(resolved) {
		return call.Result{}, call.InternalError
	}
	ctx, cancel := context.WithTimeout(ctx, e.cfg.Timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return call.Result{}, transportError(ctx, err)
	}
	c := resolved.Call()
	body, err := json.Marshal(c.Input.Arguments)
	if err != nil {
		return call.Result{}, call.InternalError
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, resolved.Target(), bytes.NewReader(body))
	if err != nil {
		return call.Result{}, call.InternalError
	}
	req.GetBody = nil // Do not replay a POST.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Request-ID", c.RequestID)
	if token := e.cfg.Token(c.Input.Tool); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	// RoundTrip performs a single exchange and never follows redirects.
	resp, err := e.transport.RoundTrip(req)
	if err != nil {
		return call.Result{}, transportError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.ContentLength > e.cfg.MaxResponseBytes {
		return call.Result{}, call.UpstreamError
	}
	if resp.StatusCode == http.StatusNoContent {
		return call.Result{RequestID: c.RequestID}, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, e.cfg.MaxResponseBytes+1))
	if err != nil {
		return call.Result{}, transportError(ctx, err)
	}
	if int64(len(data)) > e.cfg.MaxResponseBytes || !utf8.Valid(data) || !json.Valid(data) {
		return call.Result{}, call.UpstreamError
	}
	return call.Result{RequestID: c.RequestID, Value: json.RawMessage(data)}, nil
}

func transportError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}
	var netErr net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &netErr) && netErr.Timeout()) {
		return call.UpstreamTimeout
	}
	return call.UpstreamError
}
