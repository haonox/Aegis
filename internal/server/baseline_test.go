package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/haonox/Aegis/internal/audit"
	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/executor"
	"github.com/haonox/Aegis/internal/gateway"
	v1 "github.com/haonox/Aegis/internal/protocol/v1"
)

const (
	toolBody  = `{"project":"alpha","ticket_id":"T-42"}`
	toolReply = `{"status":"open"}`
)

// Both HTTP paths use the same upstream contract and synthetic tool credential.
func baselineTool(t testing.TB, calls *atomic.Int64) string {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != toolBody || r.Method != "POST" || r.URL.RequestURI() != "/tickets/read" ||
			r.Header.Get("Authorization") != "Bearer "+toolToken || r.Header.Get("X-Request-ID") == "" {
			http.Error(w, "unexpected tool request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", v1.MediaType)
		io.WriteString(w, toolReply)
	}))
	t.Cleanup(up.Close)
	return up.URL
}

type workload struct {
	name, body          string
	status              int
	decision, execution string
}

var workloads = []workload{
	{"direct", toolBody, 200, "", ""},
	{"allow", readBody, 200, "allow", "succeeded"},
	{"deny", strings.Replace(readBody, "alpha", "beta", 1), 403, "deny", "not_started"},
}

// Measure the client from constructing the request through validating the response.
func (w workload) request(client *http.Client, url string) (string, error) {
	req, err := http.NewRequest("POST", url, strings.NewReader(w.body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", v1.MediaType)
	if w.name == "direct" {
		req.Header.Set("Authorization", "Bearer "+toolToken)
		req.Header.Set("X-Request-ID", "baseline-direct")
	} else {
		req.Header.Set("Authorization", "Bearer "+agentToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != w.status {
		return "", fmt.Errorf("got HTTP %d, want %d", resp.StatusCode, w.status)
	}
	var out struct {
		ID     string          `json:"request_id"`
		Status string          `json:"status"`
		Result json.RawMessage `json:"result"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	switch w.name {
	case "direct":
		if out.Status == "open" {
			return "", nil
		}
	case "allow":
		if out.ID != "" && string(out.Result) == toolReply && out.Error.Code == "" {
			return out.ID, nil
		}
	case "deny":
		if out.ID != "" && out.Result == nil && out.Error.Code == "permission_denied" {
			return out.ID, nil
		}
	}
	return "", fmt.Errorf("invalid %s response", w.name)
}

type observation struct {
	latency time.Duration
	id      string
	err     error
}

// Closed loop: each worker waits for its response before sending another request.
func (w workload) run(client *http.Client, url string, workers int, samples []observation) {
	var group sync.WaitGroup
	for i := range min(workers, len(samples)) {
		group.Go(func() {
			for j := i; j < len(samples); j += workers {
				start := time.Now()
				id, err := w.request(client, url)
				samples[j] = observation{time.Since(start), id, err}
			}
		})
	}
	group.Wait()
}

// Read back only after timing ends. A missing, duplicate or mismatched event
// invalidates the run, as does an unexpected upstream call.
func (w workload) verify(b *testing.B, file *os.File, samples []observation, calls int64) {
	b.Helper()
	expected := int64(len(samples))
	if w.name == "deny" {
		expected = 0
	}
	pending := make(map[string]bool, len(samples))
	failures := 0
	var cause error
	for _, s := range samples {
		if s.err != nil {
			cause = s.err
			failures++
		} else if w.name != "direct" {
			if pending[s.id] {
				b.Fatal("duplicate response ID")
			}
			pending[s.id] = true
		}
	}
	b.ReportMetric(100*float64(failures)/float64(len(samples)), "error-pct")
	if failures != 0 || calls != expected {
		b.Fatalf("%d/%d unexpected responses (last error %v), upstream calls %d, want %d", failures, len(samples), cause, calls, expected)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(calls)/float64(len(samples)), "upstream/op")
	b.ReportMetric(float64(len(pending))/float64(len(samples)), "audit/op")
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var event audit.Event
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			b.Fatal(err)
		}
		if !pending[event.RequestID] || event.Principal != "support" || event.Tool != "ticket.read" ||
			event.PolicyVersion != "tickets-v1" || event.HTTPStatus != w.status || event.WriteFailed ||
			event.Decision != w.decision || event.Execution != w.execution {
			b.Fatal("unexpected audit event")
		}
		delete(pending, event.RequestID)
	}
	if err := scanner.Err(); err != nil {
		b.Fatal(err)
	}
	if len(pending) > 0 {
		b.Fatalf("%d missing audit events", len(pending))
	}
}

func BenchmarkBaseline(b *testing.B) {
	for _, workers := range []int{1, 16} {
		for _, w := range workloads {
			b.Run(fmt.Sprintf("%s/c%d", w.name, workers), func(b *testing.B) {
				w.benchmark(b, workers)
			})
		}
	}
}

func (w workload) benchmark(b *testing.B, workers int) {
	var calls atomic.Int64
	up := baselineTool(b, &calls)
	file, err := os.CreateTemp(b.TempDir(), "audit-*.jsonl")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { file.Close() })
	url := up + "/tickets/read"
	if w.name != "direct" {
		cfg := toolConfig(b, up)
		cfg.Executor.Timeout = 5 * time.Second
		url = startGatewayWithAudit(b, cfg, file)
	}
	client := &http.Client{
		Transport:     &http.Transport{MaxIdleConnsPerHost: 32, DisableCompression: true},
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	b.Cleanup(client.CloseIdleConnections)
	warmup := make([]observation, 8*workers)
	w.run(client, url, workers, warmup)
	w.verify(b, file, warmup, calls.Swap(0))
	if err := file.Truncate(0); err != nil {
		b.Fatal(err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		b.Fatal(err)
	}

	samples := make([]observation, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	w.run(client, url, workers, samples)
	b.StopTimer()
	w.verify(b, file, samples, calls.Load())
	b.ReportMetric(float64(len(w.body)), "body-B")
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "req/s")
	latencies := make([]time.Duration, b.N)
	for i, s := range samples {
		latencies[i] = s.latency
	}
	slices.Sort(latencies)
	for _, p := range []int{50, 95, 99} {
		rank := (p*len(latencies) + 99) / 100
		b.ReportMetric(float64(latencies[rank-1])/float64(time.Microsecond), fmt.Sprintf("p%d-us", p))
	}
}

// Complement the existing authentication, decoding, registry, policy and audit benchmarks.
func BenchmarkTicketStages(b *testing.B) {
	var calls atomic.Int64
	cfg := toolConfig(b, baselineTool(b, &calls))
	cfg.Executor.Timeout = 5 * time.Second
	exec := executor.New(cfg)
	b.Cleanup(exec.CloseIdleConnections)
	input, err := v1.DecodeRequest([]byte(readBody))
	if err != nil {
		b.Fatal(err)
	}
	g := gateway.Gateway{Registry: cfg.Registry, Policy: cfg.Policy}
	p := call.Principal{ID: "support"}
	grant, _, err := g.Authorize("baseline", p, input)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("bind", func(b *testing.B) {
		for b.Loop() {
			if _, err := call.Bind("baseline", p, input); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("execute", func(b *testing.B) {
		ctx := b.Context()
		for b.Loop() {
			if _, err := exec.Execute(ctx, grant); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("encode", func(b *testing.B) {
		result := call.Result{RequestID: "baseline", Value: json.RawMessage(toolReply)}
		for b.Loop() {
			if _, err := v1.EncodeSuccess(result); err != nil {
				b.Fatal(err)
			}
		}
	})
}
