package policy_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/haonox/Aegis/internal/call"
	"github.com/haonox/Aegis/internal/policy"
	"github.com/haonox/Aegis/internal/registry"
)

func catalog(t testing.TB) registry.Registry {
	t.Helper()
	params := map[string]registry.Parameter{
		"project": {Type: "string", Required: true},
		"flag":    {Type: "boolean"},
		"id":      {Type: "number"},
	}
	r, err := registry.New([]registry.Definition{
		{Name: "ticket.read", Target: "https://example.com/read", Parameters: params},
		{Name: "ticket.delete", Target: "https://example.com/delete", Parameters: params},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func resolve(t testing.TB, r registry.Registry, principal string, tool call.ToolName, args map[string]any) registry.Resolved {
	t.Helper()
	c, err := call.Bind("req_01", call.Principal{ID: principal}, call.Input{Tool: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Resolve(c)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func allow() policy.Rule {
	return policy.Rule{ID: "read-alpha", Effect: "allow", Principal: "support", Tool: "ticket.read", Equals: map[string]any{"project": "alpha"}}
}

func engine(t testing.TB, r registry.Registry, rules ...policy.Rule) policy.Engine {
	t.Helper()
	e, err := policy.New("demo-v1", rules, r)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestEvaluate(t *testing.T) {
	r := catalog(t)
	rule := allow()
	rule.Equals["flag"] = false
	e := engine(t, r, rule)
	rule.Equals["flag"] = true
	for _, tc := range []struct {
		name, principal string
		tool            call.ToolName
		args            map[string]any
		allow           bool
	}{
		{"allow", "support", "ticket.read", map[string]any{"project": "alpha", "flag": false}, true},
		{"principal", "Support", "ticket.read", map[string]any{"project": "alpha", "flag": false}, false},
		{"tool", "support", "ticket.delete", map[string]any{"project": "alpha", "flag": false}, false},
		{"project", "support", "ticket.read", map[string]any{"project": "alpha ", "flag": false}, false},
		{"missing", "support", "ticket.read", map[string]any{"project": "alpha"}, false},
		{"boolean", "support", "ticket.read", map[string]any{"project": "alpha", "flag": true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := resolve(t, r, tc.principal, tc.tool, tc.args)
			tc.args["project"] = "other"
			res.Call().Input.Arguments["project"] = "changed"
			got, err := e.Evaluate(res)
			want := call.Decision{Reason: "default_deny", PolicyVersion: "demo-v1"}
			var wantErr error = call.PermissionDenied
			if tc.allow {
				want.Allowed, want.Reason, want.RuleID = true, "explicit_allow", "read-alpha"
				wantErr = nil
			}
			if got != want || err != wantErr {
				t.Fatalf("got %+v, %v, want %+v, %v", got, err, want, wantErr)
			}
		})
	}
}

func TestDefaultDenyAndInvalidSnapshot(t *testing.T) {
	r := catalog(t)
	args := map[string]any{"project": "alpha"}
	c := resolve(t, r, "support", "ticket.read", args)
	for _, e := range []policy.Engine{{}, engine(t, r)} {
		d, err := e.Evaluate(c)
		if err != call.PermissionDenied || d.Allowed || d.Reason != "default_deny" || d.PolicyVersion == "" {
			t.Fatalf("empty policy: %+v, %v", d, err)
		}
	}
	e := engine(t, r, allow())
	foreign := resolve(t, catalog(t), "support", "ticket.read", args)
	for _, invalid := range []registry.Resolved{{}, foreign} {
		d, err := e.Evaluate(invalid)
		if err != call.InternalError || d.Allowed || d.Reason != "invalid_snapshot" {
			t.Fatalf("foreign or missing snapshot: %+v, %v", d, err)
		}
	}
}

func TestDenyOverridesAndExactNumbers(t *testing.T) {
	r := catalog(t)
	anyRead := allow()
	anyRead.AllArguments, anyRead.Equals = true, nil
	deny := allow()
	deny.ID, deny.Effect = "restricted", "deny"
	deny.Equals = map[string]any{"id": json.Number("9007199254740993")}
	for _, rules := range [][]policy.Rule{{anyRead, deny}, {deny, anyRead}} {
		e := engine(t, r, rules...)
		for _, n := range []string{"9007199254740993", "9007199254740993.0", "90071992547409930e-1", "9.007199254740993e15"} {
			c := resolve(t, r, "support", "ticket.read", map[string]any{"project": "alpha", "id": json.Number(n)})
			d, err := e.Evaluate(c)
			if err != call.PermissionDenied || d.Allowed || d.Reason != "explicit_deny" || d.RuleID != deny.ID {
				t.Fatalf("deny %s: %+v, %v", n, d, err)
			}
		}
		c := resolve(t, r, "support", "ticket.read", map[string]any{"project": "beta", "id": json.Number("9007199254740992")})
		if d, err := e.Evaluate(c); err != nil || !d.Allowed {
			t.Fatalf("distinct number: %+v, %v", d, err)
		}
		for _, n := range []string{"1e1025", "1e-1025", strings.Repeat("9", 257)} {
			c := resolve(t, r, "support", "ticket.read", map[string]any{"project": "alpha", "id": json.Number(n)})
			if d, err := e.Evaluate(c); err != call.InternalError || d.Allowed || d.Reason != "evaluation_error" {
				t.Fatalf("expected fail closed: %+v, %v", d, err)
			}
		}
	}
}

func TestInvalidPolicy(t *testing.T) {
	r := catalog(t)
	if _, err := policy.New("", []policy.Rule{allow()}, r); err == nil {
		t.Fatal("missing policy version accepted")
	}
	for _, change := range []func(*policy.Rule){
		func(p *policy.Rule) { p.ID = "read-alpha" },
		func(p *policy.Rule) { p.Principal = "*" },
		func(p *policy.Rule) { p.Effect = "permit" },
		func(p *policy.Rule) { p.Tool = "unknown" },
		func(p *policy.Rule) { p.AllArguments = true },
		func(p *policy.Rule) { p.Equals = nil },
		func(p *policy.Rule) { p.Equals = map[string]any{} },
		func(p *policy.Rule) { p.Equals["unknown"] = "x" },
		func(p *policy.Rule) { p.Equals["project"] = true },
		func(p *policy.Rule) { p.Equals["id"] = json.Number("1e999999") },
	} {
		second := allow()
		second.ID = "other"
		change(&second)
		e, err := policy.New("v1", []policy.Rule{allow(), second}, r)
		if err == nil || e.Version() != "default-deny" {
			t.Fatalf("invalid rule accepted: %+v", second)
		}
	}
}

func TestConcurrentEvaluation(t *testing.T) {
	r := catalog(t)
	e := engine(t, r, allow())
	c := resolve(t, r, "support", "ticket.read", map[string]any{"project": "alpha"})
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 200 {
				if d, err := e.Evaluate(c); err != nil || !d.Allowed {
					t.Errorf("decision: %+v, %v", d, err)
					return
				}
			}
		})
	}
	wg.Wait()
}

func BenchmarkEvaluate(b *testing.B) {
	r := catalog(b)
	for _, scenario := range []struct {
		name          string
		size          int
		samePrincipal bool
	}{
		{"one_rule", 1, false},
		{"1000_principals", 1000, false},
		{"1000_same_pair", 1000, true},
	} {
		rules := []policy.Rule{allow()}
		for i := 1; i < scenario.size; i++ {
			rule := allow()
			rule.ID = fmt.Sprintf("rule-%d", i)
			if scenario.samePrincipal {
				rule.Equals["project"] = fmt.Sprintf("project-%d", i)
			} else {
				rule.Principal = fmt.Sprintf("agent-%d", i)
			}
			rules = append(rules, rule)
		}
		e := engine(b, r, rules...)
		for _, project := range []string{"alpha", "beta"} {
			b.Run(scenario.name+"/"+project, func(b *testing.B) {
				c := resolve(b, r, "support", "ticket.read", map[string]any{"project": project})
				b.ReportAllocs()
				for b.Loop() {
					if d, _ := e.Evaluate(c); d.Allowed != (project == "alpha") {
						b.Fatal("wrong decision")
					}
				}
			})
		}
	}
}
