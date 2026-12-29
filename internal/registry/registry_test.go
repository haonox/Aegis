package registry_test

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/registry"
)

const endpoint = "https://tickets.example.com/read"

func definition() registry.Definition {
	return registry.Definition{
		Name: "ticket.read", Target: endpoint,
		Parameters: map[string]registry.Parameter{
			"project":   {Type: "string", Required: true},
			"ticket_id": {Type: "string", Required: true},
		},
	}
}

func ticket() call.Call {
	return call.Call{
		RequestID: "req_01", Principal: call.Principal{ID: "support"},
		Input: call.Input{Tool: "ticket.read", Arguments: map[string]any{"project": "alpha", "ticket_id": "T-42"}},
	}
}

func build(t testing.TB, defs ...registry.Definition) registry.Registry {
	t.Helper()
	r, err := registry.New(defs)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestEmptyAndExactLookup(t *testing.T) {
	empty := build(t)
	if _, err := empty.Resolve(ticket()); err != call.ToolNotFound || empty.Len() != 0 {
		t.Fatalf("empty registry: len %d, error %v", empty.Len(), err)
	}
	r := build(t, definition())
	for _, name := range []call.ToolName{"ticket", "Ticket.Read", "ticket.read ", "ticket.*", "ticket.delete"} {
		if _, ok := r.Lookup(name); ok {
			t.Errorf("unexpected match for %q", name)
		}
	}
}

func TestRejectInvalidDefinitionsAtomically(t *testing.T) {
	verify := func(t *testing.T, bad registry.Definition) {
		t.Helper()
		r, err := registry.New([]registry.Definition{definition(), bad})
		if err == nil || r.Len() != 0 {
			t.Fatalf("invalid definition produced %d tools and error %v", r.Len(), err)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("error disclosed target credentials: %v", err)
		}
	}
	verify(t, definition())
	verify(t, registry.Definition{Name: "ticket/invalid", Target: endpoint})
	for _, target := range []string{
		"", "/read", "//example.com", "https://", "ftp://example.com/read",
		"https://user:secret@example.com", "https://example.com?key=secret",
		"https://example.com/path#section", "http://localhost:0", "http://localhost:65536",
		"http://localhost:", "http://localhost:abc", "http://example.com/{project}",
		"http://example.com/a b", "http://[garbage]", "http://a:4:80",
	} {
		t.Run(target, func(t *testing.T) {
			verify(t, registry.Definition{Name: "other", Target: target})
		})
	}
	for _, params := range []map[string]registry.Parameter{
		{"": {Type: "string"}}, {" id": {Type: "string"}}, {"id": {}}, {"id": {Type: "array"}},
	} {
		verify(t, registry.Definition{Name: "other", Target: endpoint, Parameters: params})
	}
}

func TestSnapshots(t *testing.T) {
	def := definition()
	r := build(t, def)
	def.Target = "https://changed.example.com"
	delete(def.Parameters, "project")
	tool, ok := r.Lookup("ticket.read")
	if !ok || tool.Name != "ticket.read" || tool.Target != endpoint {
		t.Fatalf("lookup: %+v, found %t", tool, ok)
	}
	tool.Target = "https://changed.example.com"
	bound := ticket()
	resolved, err := r.Resolve(bound)
	if err != nil {
		t.Fatal(err)
	}
	bound.Input.Arguments["project"] = "beta"
	if !r.Owns(resolved) || build(t, definition()).Owns(resolved) || r.Owns(registry.Resolved{}) {
		t.Fatal("resolved call lost its registry identity")
	}
	if !tool.Accepts("project", "alpha") || tool.Accepts("project", false) || tool.Accepts("role", "support") {
		t.Fatal("unexpected parameter validation")
	}
	if v, ok := resolved.Argument("project"); !ok || v != "alpha" || resolved.Principal() != bound.Principal || resolved.ToolName() != bound.Input.Tool {
		t.Fatal("unexpected scalar view of the resolved call")
	}
	copy := resolved.Call()
	copy.Input.Arguments["project"] = "gamma"
	if got := resolved.Call(); got.Input.Arguments["project"] != "alpha" || got.Principal.ID != "support" ||
		got.RequestID != "req_01" || got.Input.Tool != "ticket.read" || resolved.Target() != endpoint {
		t.Fatalf("mutated snapshot: %+v, target %q", got, resolved.Target())
	}
}

func TestResolveFailures(t *testing.T) {
	r := build(t, definition())
	for _, tc := range []struct {
		name   string
		change func(*call.Call)
		want   call.Code
	}{
		{"unauthenticated", func(c *call.Call) { c.Principal.ID = ""; c.Input.Tool = "unknown" }, call.Unauthenticated},
		{"unknown", func(c *call.Call) { c.Input.Tool = "ticket.unknown" }, call.ToolNotFound},
		{"missing", func(c *call.Call) { delete(c.Input.Arguments, "project") }, call.InvalidArguments},
		{"blank", func(c *call.Call) { c.Input.Arguments["project"] = " \t" }, call.InvalidArguments},
		{"wrong type", func(c *call.Call) { c.Input.Arguments["project"] = true }, call.InvalidArguments},
		{"null", func(c *call.Call) { c.Input.Arguments["project"] = nil }, call.InvalidArguments},
		{"nested", func(c *call.Call) { c.Input.Arguments["project"] = map[string]any{} }, call.InvalidArguments},
		{"redirect", func(c *call.Call) { c.Input.Arguments["target"] = "http://example.org" }, call.InvalidArguments},
		{"wrong case", func(c *call.Call) { delete(c.Input.Arguments, "project"); c.Input.Arguments["Project"] = "alpha" }, call.InvalidArguments},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := ticket()
			tc.change(&c)
			res, err := r.Resolve(c)
			if err != tc.want || res.Target() != "" {
				t.Fatalf("target %q, error %v, want %v", res.Target(), err, tc.want)
			}
		})
	}
}

func TestScalarParameters(t *testing.T) {
	d := definition()
	d.Parameters = map[string]registry.Parameter{"id": {Type: "number", Required: true}, "flag": {Type: "boolean"}}
	r := build(t, d, registry.Definition{Name: "ping", Target: "http://[::1]:9091/ping"})
	c := ticket()
	for _, args := range []map[string]any{
		{"id": json.Number("9007199254740993")}, {"id": json.Number("1.2e-3"), "flag": false},
	} {
		c.Input.Arguments = args
		res, err := r.Resolve(c)
		if err != nil || res.Call().Input.Arguments["id"] != args["id"] {
			t.Fatalf("number did not round trip: %v, %v", args, err)
		}
	}
	for _, args := range []map[string]any{
		{"flag": false}, {"id": "1"}, {"id": json.Number("")}, {"id": json.Number("NaN")},
		{"id": json.Number("1"), "flag": "true"}, {"id": json.Number("1"), "flag": nil},
	} {
		c.Input.Arguments = args
		if _, err := r.Resolve(c); err != call.InvalidArguments {
			t.Errorf("unexpected error %v for %v", err, args)
		}
	}
	c.Input = call.Input{Tool: "ping", Arguments: map[string]any{}}
	if _, err := r.Resolve(c); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentResolve(t *testing.T) {
	r := build(t, definition())
	c := ticket()
	var group sync.WaitGroup
	for range 16 {
		group.Go(func() {
			for range 100 {
				res, err := r.Resolve(c)
				if err != nil || res.Target() != endpoint {
					t.Errorf("concurrent resolve: %v, %q", err, res.Target())
					return
				}
				got := res.Call()
				if got.Input.Arguments["project"] != "alpha" {
					t.Error("shared mutable arguments")
					return
				}
				got.Input.Arguments["project"] = "beta"
			}
		})
	}
	group.Wait()
}

func BenchmarkLookup(b *testing.B) {
	r := build(b, definition())
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := r.Lookup("ticket.read"); !ok {
			b.Fatal("missing tool")
		}
	}
}

func BenchmarkResolve(b *testing.B) {
	r := build(b, definition())
	c := ticket()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.Resolve(c); err != nil {
			b.Fatal(err)
		}
	}
}
