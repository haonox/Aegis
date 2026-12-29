package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/haonox/Aegis/internal/call"
)

const basePolicy = `
auth:
  token_env: {support: AEGIS_TEST_TOKEN}
tools:
  - name: lookup
    target: https://example.com/read
    parameters:
      active: {type: boolean}
      id: {type: number}
policy:
  version: v1
  rules:
    - id: lookup-active
      effect: allow
      principal: support
      tool: lookup
      equals: {active: false, id: 9007199254740993}
`

func TestPolicyConfig(t *testing.T) {
	t.Setenv("AEGIS_TEST_TOKEN", strings.Repeat("x", 32))
	cfg, err := decode(strings.NewReader(basePolicy))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"9007199254740993", "9007199254740992"} {
		c := call.Call{RequestID: "req", Principal: call.Principal{ID: "support"}, Input: call.Input{Tool: "lookup", Arguments: map[string]any{"active": false, "id": json.Number(id)}}}
		res, err := cfg.Registry.Resolve(c)
		if err != nil {
			t.Fatal(err)
		}
		d, err := cfg.Policy.Evaluate(res)
		want := id == "9007199254740993"
		if d.Allowed != want || (err == nil) != want {
			t.Fatalf("id %s: %+v, %v", id, d, err)
		}
	}
}

func TestInvalidPolicyConfig(t *testing.T) {
	t.Setenv("AEGIS_TEST_TOKEN", strings.Repeat("x", 32))
	for _, tc := range []struct{ from, to string }{
		{"version: v1", ""},
		{"rules:", "rules:\n    - null"},
		{"principal: support", "principal: typo"},
		{"tool: lookup", "tool: typo"},
		{"effect: allow", "effect: unknown"},
		{"equals:", "equal:"},
		{"active: false", "active: []"},
		{"active: false", "active: null"},
		{"active: false", "active: !!bool invalid"},
		{"active: false", "active: \"false\""},
		{"active: false", "typo: false"},
		{"active: false", "active: false, active: true"},
		{"equals:", "all_arguments: true\n      equals:"},
		{"9007199254740993", "1.0e+1025"},
	} {
		y := strings.Replace(basePolicy, tc.from, tc.to, 1)
		cfg, err := decode(strings.NewReader(y))
		if err == nil || cfg.Registry.Len() != 0 || cfg.Auth.Len() != 0 {
			t.Errorf("accepted or partially loaded invalid policy with %q", tc.to)
		}
	}
}
